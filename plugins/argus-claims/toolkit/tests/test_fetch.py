# SPDX-License-Identifier: Apache-2.0
"""Tests for toolkit/fetch.py: the fetch stage in the tool, with the egress guard (D-05, D-17, D-19).
A local server stands in for the web: an injected resolver gives each test host the addresses a test needs, and an
injected connector sends the vetted address to the local server (plain TCP). One test does a real TLS handshake."""
import hashlib
import http.server
import importlib.util
import ipaddress
import json
import os
import pathlib
import shutil
import socket
import ssl
import struct
import subprocess
import tempfile
import threading
import time
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
spec = importlib.util.spec_from_file_location("fetch", os.path.join(os.path.dirname(HERE), "fetch.py"))
F = importlib.util.module_from_spec(spec)
spec.loader.exec_module(F)

PUBLIC, OTHER_PUBLIC, PRIVATE = "93.184.216.34", "93.184.216.35", "10.0.0.5"
ROBOTS = {  # review 6 F2: RFC 9309 cases, by host
    "longest.example": (200, "User-agent: *\nAllow: /\nDisallow: /private/\n"),
    "substring.example": (200, "User-agent: a\nAllow: /\n\nUser-agent: ArgusClaims\nDisallow: /\n"),
    "combined.example": (200, "User-agent: ArgusClaims\nDisallow: /a\n\nUser-agent: argusclaims\nDisallow: /b\n"),
    "tie.example": (200, "User-agent: *\nDisallow: /page\nAllow: /page\n"),
    "wild.example": (200, "User-agent: *\nDisallow: /*.pdf$\n"),
    "ours-over-star.example": (200, "User-agent: *\nDisallow: /\n\nUser-agent: ArgusClaims\nAllow: /\n"),
    "forbidden-robots.example": (403, "no"),
    # mutation round 9: grouping, comments, product tokens, ties, bytes that aren't UTF-8, status boundaries
    "ua-share.example": (200, "User-agent: ArgusClaims\nUser-agent: other\nDisallow: /page\n"),
    "nocolon.example": (200, "User-agent: *\nDisallow: /a\nuser-agent\nDisallow: /page\n"),
    "early-rule.example": (200, "Disallow: /page\nUser-agent: *\nAllow: /\n"),
    "tie-reverse.example": (200, "User-agent: *\nAllow: /page\nDisallow: /page\n"),
    "short-allow.example": (200, "User-agent: *\nDisallow: /page\nAllow: /\n"),
    "comment.example": (200, "User-agent: * # everyone\nDisallow: /page # not this one\n"),
    "version.example": (200, "User-agent: *\nAllow: /\n\nUser-agent: ArgusClaims/1.0\nDisallow: /page\n"),
    "latin.example": (200, b"# caf\xe9\nUser-agent: *\nDisallow: /page\n"),
    "r300.example": (300, "User-agent: *\nAllow: /\n"),
    "r400.example": (400, "User-agent: *\nDisallow: /\n"),
}
PAGE = b"<html><body>We build houses.</body></html>"
SEEN = []  # (host, path, user-agent) for every request the server answered
HEADERS = []  # (path, the request's headers) for every request the server answered


class Handler(http.server.BaseHTTPRequestHandler):
    def log_message(self, *a):
        pass

    def handle(self):
        try:
            super().handle()
        except (BrokenPipeError, ConnectionResetError, ssl.SSLError):
            pass  # the client hung up on purpose (too large, refused TLS)

    def finish(self):
        try:
            super().finish()
        except (OSError, ValueError):
            pass  # /reset closed the connection itself

    def send(self, status, body=b"", ctype="text/html; charset=utf-8", headers=()):
        self.send_response(status)
        self.send_header("Content-Type", ctype)
        self.send_header("Content-Length", str(len(body)))
        for k, v in headers:
            self.send_header(k, v)
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        host, path = self.headers.get("Host", ""), self.path
        SEEN.append((host, path, self.headers.get("User-Agent")))
        HEADERS.append((path, dict(self.headers)))
        if path == "/robots.txt" and host in ROBOTS:
            status, text = ROBOTS[host]
            return self.send(status, text if isinstance(text, bytes) else text.encode(), "text/plain")
        if host == "robots-loop.example" and path.startswith("/robots"):  # robots.txt redirects for ever
            return self.send(302, b"", headers=[("Location", f"/robots-{len(path)}")])
        if path[:2] == "/r" and path[2:].isdigit():  # /rNNN answers NNN, with a Location to /page
            return self.send(int(path[2:]), b"", headers=[("Location", "/page")])
        if path == "/located":  # a 200 that also carries a Location
            return self.send(200, PAGE, headers=[("Location", "https://evil.example/page")])
        if path == "/big-slow":  # declares too much, then takes its time
            self.send_response(200)
            self.send_header("Content-Type", "text/plain")
            self.send_header("Content-Length", "5000")
            self.end_headers()
            self.wfile.flush()
            time.sleep(2)
            self.wfile.write(b"x" * 5000)
            return
        if path == "/no-length-big":  # no Content-Length: the size is only known by reading
            self.send_response(200)
            self.send_header("Content-Type", "text/plain")
            self.end_headers()
            self.wfile.write(b"x" * 5000)
            return
        if path == "/garbage":
            self.wfile.write(b"NOT HTTP AT ALL\r\n\r\n")
            return
        if path == "/badchunk":
            self.send_response(200)
            self.send_header("Content-Type", "text/plain")
            self.send_header("Transfer-Encoding", "chunked")
            self.end_headers()
            self.wfile.write(b"zz\r\nhello\r\n0\r\n\r\n")
            return
        if path == "/reset":  # headers, part of the body, then a TCP reset
            self.send_response(200)
            self.send_header("Content-Type", "text/plain")
            self.send_header("Content-Length", "100")
            self.end_headers()
            self.wfile.write(b"0123456789")
            self.wfile.flush()
            time.sleep(0.2)
            self.connection.setsockopt(socket.SOL_SOCKET, socket.SO_LINGER, struct.pack("ii", 1, 0))
            self.connection.close()
            return
        if path == "/pause":
            time.sleep(0.3)
            return self.send(200, PAGE)
        if path == "/drip-headers":  # the status line and headers, one byte at a time
            for b in b"HTTP/1.1 200 OK\r\nContent-Type: text/html\r\nContent-Length: 2\r\n\r\nok":
                self.wfile.write(bytes([b]))
                self.wfile.flush()
                time.sleep(0.1)
            return
        if path == "/drip-body":
            self.send_response(200)
            self.send_header("Content-Type", "text/html")
            self.send_header("Content-Length", "40")
            self.end_headers()
            for _ in range(40):
                self.wfile.write(b"x")
                self.wfile.flush()
                time.sleep(0.1)
            return
        if path == "/bounce":
            return self.send(302, b"moved", headers=[("Location", "https://a.example:99999/")])
        if path == "/moved":
            return self.send(301, b"moved here", headers=[("Location", "/page")])
        if path == "/robots.txt":
            if host == "b.example":
                return self.send(200, b"User-agent: ArgusClaims\nDisallow: /secret\n", "text/plain")
            if host == "c.example":
                return self.send(500, b"oops", "text/plain")
            if host == "e.example":
                return self.send(200, b"User-agent: *\nDisallow: /\n", "text/plain")
            return self.send(404, b"no robots", "text/plain")
        route = {
            "/": (200, b"<html>home</html>", "text/html"),
            "/page": (200, PAGE, "text/html; charset=utf-8"),
            "/data": (200, b'{"a": 1}', "application/json"),
            "/feed": (200, b"<rss/>", "application/rss+xml"),
            "/img": (200, b"\x89PNG....", "image/png"),
            "/app.js": (200, b"var claim = 'fast';", "application/javascript; charset=utf-8"),
            "/old.js": (200, b"var claim = 'fast';", "text/javascript"),
            "/x.js": (200, b"var claim = 'fast';", "application/x-javascript"),
            "/tx.js": (200, b"var claim = 'fast';", "text/x-javascript"),
            "/e.js": (200, b"var claim = 'fast';", "text/ecmascript"),
            "/notes.txt": (200, b"javascript is fast", "text/plain"),
            "/style.css": (200, b"p { color: red }", "text/css"),
            "/missing": (404, b"not here", "text/html"),
            "/private": (401, b"sign in", "text/html"),
            "/forbidden": (403, b"no", "text/html"),
            "/exact": (200, b"x" * 1000, "text/plain"),
            "/docs/login": (200, PAGE, "text/html"),
        }
        if path == "/go-sso":
            return self.send(302, b"", headers=[("Location", "/sso")])
        if path in route:
            return self.send(*route[path])
        if path.startswith("/hop"):  # /hopN redirects to /hop(N-1); /hop0 is the page
            n = int(path[4:])
            return self.send(200, PAGE) if n == 0 else self.send(302, b"", headers=[("Location", f"/hop{n - 1}")])
        if path == "/to-evil":
            return self.send(302, b"", headers=[("Location", "https://evil.example/page")])
        if path == "/to-http":
            return self.send(302, b"", headers=[("Location", "http://a.example/page")])
        if path == "/to-login":
            return self.send(302, b"", headers=[("Location", "/account/sign-in?next=/x")])
        if path == "/big":
            return self.send(200, b"x" * 5000, "text/plain")
        if path == "/slow":
            time.sleep(1.5)
            return self.send(200, PAGE)
        if path in ("/a-b", "/a_b", "/A-B/"):
            return self.send(200, path.encode(), "text/html")
        if path == "/secret":
            return self.send(200, b"secret", "text/html")
        return self.send(404, b"no route", "text/html")


class Fixture(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        cls.port = cls.server.server_address[1]
        threading.Thread(target=cls.server.serve_forever, daemon=True).start()

    @classmethod
    def tearDownClass(cls):
        cls.server.shutdown()

    def setUp(self):
        SEEN.clear()
        self.tmp = tempfile.TemporaryDirectory()
        self.run = pathlib.Path(self.tmp.name)
        self.dialled = []
        self.names = {h: [PUBLIC] for h in ("a.example", "b.example", "c.example", "d.example", "e.example", *ROBOTS)}
        self.names["nat64.example"] = ["64:ff9b::a9fe:a9fe"]
        self.names["two.example"] = [OTHER_PUBLIC, PUBLIC]
        self.refuse_dial = set()
        self.names["evil.example"] = [PRIVATE]
        self.names["mixed.example"] = [PUBLIC, PRIVATE]

        def resolver(host):
            if host not in self.names:
                raise socket.gaierror("no such name")
            return list(self.names[host])

        def connector(ip, port, host, timeout):
            self.dialled.append((ip, port, host))
            if ip in self.refuse_dial:
                raise ConnectionRefusedError("closed")
            return socket.create_connection(("127.0.0.1", self.port), timeout=timeout)
        self.fetcher = F.Fetcher(resolver=resolver, connector=connector, timeout=1.0, max_bytes=1000)

    def tearDown(self):
        self.tmp.cleanup()

    def fetch(self, *sources):
        return F.fetch_sources(self.run, [{"url": s} if isinstance(s, str) else s for s in sources], self.fetcher)

    def cache(self):
        return json.loads((self.run / "http-cache.json").read_text(encoding="utf-8"))

    def status(self, url):
        return self.cache()[url]["status"]


class Addresses(unittest.TestCase):
    def test_only_global_addresses_pass(self):
        for ip in ("10.0.0.1", "127.0.0.1", "169.254.169.254", "168.63.129.16", "100.64.0.1", "172.16.0.1", "192.168.1.1",
                   "224.0.0.1", "0.0.0.0", "::1", "fc00::1", "fe80::1", "::ffff:10.0.0.1", "::ffff:127.0.0.1",
                   "::ffff:8.8.8.8", "not-an-ip"):  # every IPv4-mapped address is refused (the design's list)
            with self.subTest(ip=ip):
                self.assertFalse(F.is_public(ip))
        for ip in ("8.8.8.8", "93.184.216.34", "2001:4860:4860::8888"):
            with self.subTest(ip=ip):
                self.assertTrue(F.is_public(ip))

    def test_configured_cidrs_are_refused_too(self):
        self.assertTrue(F.is_public("20.1.2.3"))
        self.assertFalse(F.is_public("20.1.2.3", extra=("20.0.0.0/8",)))

    def test_the_user_agent_is_the_honest_one(self):
        self.assertEqual(F.USER_AGENT, "Mozilla/5.0 (compatible; ArgusClaims/1.0; +https://onedroid.ai/evidence/method)")


class Fetching(Fixture):
    def test_a_page_is_snapshotted_hashed_cached_and_logged(self):
        self.fetch("https://a.example/page")
        sha = hashlib.sha256(PAGE).hexdigest()
        self.assertEqual((self.run / "sources" / "a.example-page.html").read_bytes(), PAGE)
        self.assertEqual((self.run / "http-bodies" / sha).read_bytes(), PAGE)
        self.assertEqual((self.run / "sources.sha256").read_text(encoding="utf-8"), f"{sha}  sources/a.example-page.html\n")
        self.assertEqual(self.cache()["https://a.example/page"], {"status": 200, "sha256": sha, "bytes": len(PAGE)})
        log = [json.loads(l) for l in (self.run / "fetch-log.jsonl").read_text(encoding="utf-8").splitlines()]
        page = [l for l in log if l["url"] == "https://a.example/page"]
        self.assertEqual([(l["host"], l["ip"], l["status"], l["bytes"]) for l in page], [("a.example", PUBLIC, 200, len(PAGE))])
        self.assertIsInstance(page[0]["ms"], int)
        self.assertEqual(json.loads((self.run / "run.json").read_text(encoding="utf-8"))["hosts"], ["a.example"])

    def test_the_vetted_address_is_dialled_with_the_honest_user_agent(self):
        self.fetch("https://a.example/page")
        self.assertIn((PUBLIC, 443, "a.example"), self.dialled)
        self.assertIn(("a.example", "/page", F.USER_AGENT), SEEN)

    def test_text_types_and_their_extensions(self):
        self.fetch("https://a.example/data", "https://a.example/feed", "https://a.example/")
        self.assertTrue((self.run / "sources" / "a.example-data.json").is_file())
        self.assertTrue((self.run / "sources" / "a.example-feed.xml").is_file())
        self.assertTrue((self.run / "sources" / "a.example-index.html").is_file())

    def test_a_non_text_200_is_recorded_not_snapshotted(self):
        self.fetch("https://a.example/img")
        self.assertEqual(self.status("https://a.example/img"), "error:not-text")
        self.assertEqual(list((self.run / "sources").glob("*img*")), [])

    def test_a_script_is_not_text_whichever_type_names_it(self):
        # text/javascript matched text/* and was read, while application/javascript was refused: one script, two answers
        # text/x-javascript and text/ecmascript also pass TEXT, so only SCRIPT's (x-)? and ecmascript refuse them
        scripts = ("app.js", "old.js", "x.js", "tx.js", "e.js")
        self.fetch(*(f"https://a.example/{p}" for p in scripts))
        self.assertEqual([self.status(f"https://a.example/{p}") for p in scripts], ["error:not-text"] * len(scripts))
        self.assertEqual(list((self.run / "sources").glob("*js*")), [])

    def test_other_text_types_are_still_read(self):
        self.fetch("https://a.example/notes.txt", "https://a.example/style.css")
        self.assertEqual([self.status(f"https://a.example/{p}") for p in ("notes.txt", "style.css")], [200, 200])
        self.assertEqual(len(list((self.run / "sources").iterdir())), 2)

    def test_another_status_is_recorded_with_its_body_hash_not_snapshotted(self):
        self.fetch("https://a.example/missing")
        entry = self.cache()["https://a.example/missing"]
        self.assertEqual((entry["status"], entry["sha256"]), (404, hashlib.sha256(b"not here").hexdigest()))
        self.assertTrue((self.run / "http-bodies" / entry["sha256"]).is_file())
        self.assertEqual(list((self.run / "sources").glob("*missing*")), [])

    def test_sign_in_is_not_public(self):
        self.fetch("https://a.example/private", "https://a.example/forbidden", "https://a.example/to-login")
        for url in ("https://a.example/private", "https://a.example/forbidden", "https://a.example/to-login"):
            with self.subTest(url=url):
                self.assertEqual(self.status(url), "error:not-public")

    def test_names_collide_in_the_order_given(self):
        self.fetch("https://a.example/a-b", "https://a.example/a_b", "https://a.example/A-B/")
        self.assertEqual(sorted(p.name for p in (self.run / "sources").iterdir()),
                         ["a.example-a-b-2.html", "a.example-a-b-3.html", "a.example-a-b.html"])
        self.assertEqual((self.run / "sources" / "a.example-a-b-2.html").read_bytes(), b"/a_b")

    def test_a_long_path_is_cut_to_80(self):
        self.assertEqual(len(F.slug("/" + "x" * 200)), 80)
        self.assertEqual(F.slug("/Über/Café--Menu?q=1"), "ber-caf-menu")
        self.assertEqual(F.slug(""), "index")

    def test_a_stored_response_is_never_fetched_again(self):
        self.fetch("https://a.example/page")
        before = len(SEEN)
        self.fetch("https://a.example/page")
        self.assertEqual(len(SEEN), before)

    def test_a_repo_source_goes_through_the_guard(self):  # 2b: GitHub's hosts get no exemption
        self.names["api.github.com"] = [PRIVATE]
        self.fetch({"github_repo": "o/r@main"})
        self.assertEqual(self.status("github:o/r@main"), "error:host-not-public")
        self.assertEqual(self.status("https://api.github.com/repos/o/r"), "error:host-not-public")
        self.assertEqual(self.dialled, [])


class Guard(Fixture):
    def test_http_is_refused_without_a_connection(self):
        self.fetch("http://a.example/page")
        self.assertEqual(self.status("http://a.example/page"), "error:scheme-not-https")
        self.assertEqual(self.dialled, [])

    def test_a_private_or_mixed_host_is_refused_without_a_connection(self):
        self.fetch("https://evil.example/page", "https://mixed.example/page")
        self.assertEqual(self.status("https://evil.example/page"), "error:host-not-public")
        self.assertEqual(self.status("https://mixed.example/page"), "error:host-not-public")
        self.assertEqual(self.dialled, [])

    def test_an_unknown_host(self):
        self.fetch("https://nowhere.example/page")
        self.assertEqual(self.status("https://nowhere.example/page"), "error:host-not-found")

    def test_every_redirect_is_checked_again(self):
        self.fetch("https://a.example/to-evil", "https://a.example/to-http")
        self.assertEqual(self.status("https://a.example/to-evil"), "error:host-not-public")
        self.assertEqual(self.status("https://a.example/to-http"), "error:scheme-not-https")
        self.assertNotIn(PRIVATE, [ip for ip, _p, _h in self.dialled])

    def test_three_redirects_pass_a_fourth_does_not(self):
        self.fetch("https://a.example/hop3", "https://a.example/hop4")
        entry = self.cache()["https://a.example/hop3"]
        self.assertEqual((entry["status"], entry["final_url"]), (200, "https://a.example/hop0"))
        self.assertEqual(self.status("https://a.example/hop4"), "error:too-many-redirects")

    def test_size_and_time_limits(self):
        self.fetch("https://a.example/big", "https://a.example/slow")
        self.assertEqual(self.status("https://a.example/big"), "error:too-large")
        self.assertEqual(self.status("https://a.example/slow"), "error:timeout")


class AllowedHosts(Fixture):
    """Slice 2b: http_get may reach only the run's hosts, every redirect hop included (R-04.1)."""

    def allowed(self, hosts):
        return F.Fetcher(resolver=self.fetcher.resolver, connector=self.fetcher.connector, timeout=1.0, max_bytes=1000,
                         allowed_hosts=hosts)

    def test_another_host_is_refused_before_any_lookup_or_connection(self):
        looked_up = []
        fetcher = F.Fetcher(resolver=lambda h: looked_up.append(h) or [PUBLIC], connector=self.fetcher.connector,
                            timeout=1.0, allowed_hosts={"a.example"})
        got = fetcher.get("https://b.example/page")
        self.assertEqual(got["status"], "error:host-not-allowed")
        self.assertIsNone(got["body"])
        self.assertEqual((looked_up, self.dialled), ([], []))
        self.assertEqual(fetcher.log[-1]["status"], "error:host-not-allowed")

    def test_an_allowed_host_is_fetched_as_before(self):
        self.assertEqual(self.allowed({"a.example"}).get("https://a.example/page")["status"], 200)

    def test_a_redirect_to_another_host_is_refused(self):
        got = self.allowed({"a.example"}).get("https://a.example/to-evil")
        self.assertEqual((got["status"], got.get("redirect")), ("error:host-not-allowed", "https://evil.example/page"))
        self.assertNotIn(PRIVATE, [ip for ip, _p, _h in self.dialled])

    def test_hosts_compare_lower_cased(self):
        fetcher = self.allowed({"A.Example"})
        self.assertEqual(fetcher.allowed_hosts, frozenset({"a.example"}))
        self.assertEqual(fetcher.get("https://A.EXAMPLE/page")["status"], 200)

    def test_without_a_list_every_public_host_is_allowed(self):
        self.assertIsNone(self.fetcher.allowed_hosts)
        self.assertEqual(self.fetcher.get("https://b.example/page")["status"], 200)


class Robots(Fixture):
    def test_a_disallowed_path_is_refused_and_robots_read_once(self):
        self.fetch("https://b.example/secret", "https://b.example/page")
        self.assertEqual(self.status("https://b.example/secret"), "error:robots-disallow")
        self.assertEqual(self.status("https://b.example/page"), 200)
        self.assertEqual(sum(1 for h, p, _ua in SEEN if (h, p) == ("b.example", "/robots.txt")), 1)
        self.assertNotIn(("b.example", "/secret"), [(h, p) for h, p, _ua in SEEN])

    def test_a_star_rule_applies_to_us(self):
        self.fetch("https://e.example/page")
        self.assertEqual(self.status("https://e.example/page"), "error:robots-disallow")

    def test_a_host_refused_while_reading_robots_is_reported_as_itself(self):
        def connector(ip, port, host, timeout):
            raise ConnectionRefusedError("closed")
        fetcher = F.Fetcher(resolver=lambda host: [PUBLIC], connector=connector, timeout=1.0)
        self.assertEqual(fetcher.get("https://a.example/page")["status"], "error:connect-failed")

    def test_robots_4xx_means_no_rules_and_5xx_means_none_allowed(self):
        self.fetch("https://d.example/page", "https://c.example/page")
        self.assertEqual(self.status("https://d.example/page"), 200)
        self.assertEqual(self.status("https://c.example/page"), "error:robots-unavailable")


class RobotsRetry(unittest.TestCase):
    """D-19 (amended 25 Nov, a review; issue #8): a failed robots.txt read refuses the call that hit it and is kept
    only ROBOTS_RETRY_SECONDS on time.monotonic; what robots.txt said (here a 404) is kept for the run."""

    def run_calls(self, robots_status, clocks):
        from unittest import mock
        seen, now = [], [0.0]

        def request(_self, ips, port, host, target, max_bytes=None, accept=None):
            seen.append(target)
            if target == "/robots.txt":
                return robots_status, {"content-type": "text/plain"}, b""
            return 200, {"content-type": "text/html"}, b"<p>ok</p>\n"

        fetcher = F.Fetcher(resolver=lambda host: [PUBLIC])
        statuses = []
        with mock.patch.object(F.Fetcher, "_request", request), \
                mock.patch.object(F.time, "monotonic", lambda: now[0]):
            for t in clocks:
                now[0] = t
                statuses.append(fetcher.get("https://a.example/page")["status"])
        return statuses, seen

    def test_a_failure_is_kept_for_the_window_then_robots_is_read_again(self):
        self.assertEqual(F.ROBOTS_RETRY_SECONDS, 60)
        statuses, seen = self.run_calls(503, [1000.0, 1000.0 + F.ROBOTS_RETRY_SECONDS - 1])
        self.assertEqual(statuses, ["error:robots-unavailable"] * 2)
        self.assertEqual(seen.count("/robots.txt"), 1)  # call 2 inside the window: no second robots read
        self.assertNotIn("/page", seen)

    def test_after_the_window_robots_is_read_again_and_the_page_fetched(self):
        from unittest import mock
        answers, now, seen = iter([503, 200]), [0.0], []

        def request(_self, ips, port, host, target, max_bytes=None, accept=None):
            seen.append(target)
            if target == "/robots.txt":
                return next(answers), {"content-type": "text/plain"}, b"User-agent: *\nAllow: /\n"
            return 200, {"content-type": "text/html"}, b"<p>ok</p>\n"

        fetcher = F.Fetcher(resolver=lambda host: [PUBLIC])
        got = []
        with mock.patch.object(F.Fetcher, "_request", request), \
                mock.patch.object(F.time, "monotonic", lambda: now[0]):
            for t in (1000.0, 1030.0, 1000.0 + F.ROBOTS_RETRY_SECONDS):
                now[0] = t
                got.append(fetcher.get("https://a.example/page")["status"])
        self.assertEqual(got, ["error:robots-unavailable", "error:robots-unavailable", 200])
        self.assertEqual(seen, ["/robots.txt", "/robots.txt", "/page"])

    def test_a_404_robots_is_kept_for_the_run(self):
        statuses, seen = self.run_calls(404, [1000.0, 1000.0 + 10 * F.ROBOTS_RETRY_SECONDS])
        self.assertEqual(statuses, [200, 200])
        self.assertEqual(seen.count("/robots.txt"), 1)


class ReviewSix(Fixture):
    """argus-claims-qa/review6: the whole-response deadline, RFC 9309, refusals that must not crash, the IPv6 forms that
    carry IPv4, the written files; plus the hardening it suggested (port 443, no credentials, every vetted address)."""

    def test_a_slow_server_is_cut_off_at_the_deadline(self):  # F1
        for path in ("/drip-headers", "/drip-body"):
            with self.subTest(path=path):
                started = time.monotonic()
                got = self.fetcher.get(f"https://a.example{path}")
                self.assertEqual(got["status"], "error:timeout")
                self.assertLess(time.monotonic() - started, 2.5)

    def test_robots_is_read_the_rfc_9309_way(self):  # F2
        for url, expected in (("https://longest.example/private/report", "error:robots-disallow"),
                              ("https://longest.example/page", 200),
                              ("https://substring.example/page", "error:robots-disallow"),
                              ("https://combined.example/a", "error:robots-disallow"),
                              ("https://combined.example/b", "error:robots-disallow"),
                              ("https://combined.example/page", 200),
                              ("https://tie.example/page", 200),
                              ("https://wild.example/doc.pdf", "error:robots-disallow"),
                              ("https://ours-over-star.example/page", 200),
                              ("https://forbidden-robots.example/page", 200)):
            with self.subTest(url=url):
                self.assertEqual(self.fetcher.get(url)["status"], expected)

    def test_robots_rules(self):
        rules = F.robots_rules("User-agent: *\nDisallow: /*.pdf$\nDisallow: /tmp\nAllow: /tmp/ok\n", "ArgusClaims")
        for path, allowed in (("/doc.pdf", False), ("/doc.pdf?x=1", True), ("/doc.html", True), ("/tmp/x", False),
                              ("/tmp/ok/1", True), ("/", True)):
            with self.subTest(path=path):
                self.assertEqual(F.robots_allow(rules, path), allowed)
        self.assertTrue(F.robots_allow(F.robots_rules("User-agent: *\nDisallow:\n", "ArgusClaims"), "/x"))

    def test_untrusted_urls_never_crash_the_stage(self):  # F3
        self.fetch("https://a.example:99999/", "https://a.example/bounce", "https://a.example/page")
        self.assertEqual(self.status("https://a.example:99999/"), "error:bad-url")
        bounce = self.cache()["https://a.example/bounce"]
        self.assertEqual((bounce["status"], bounce["redirect"]), ("error:bad-url", "https://a.example:99999/"))
        self.assertEqual(self.status("https://a.example/page"), 200)  # the stage carried on after both

    def test_the_stage_files_are_written_even_when_something_breaks(self):
        class Broken:
            log, bodies = [], []

            def get(self, url):
                raise RuntimeError("bug")
        with self.assertRaises(RuntimeError):
            F.fetch_sources(self.run, [{"url": "https://a.example/page"}], Broken())
        for name in ("http-cache.json", "sources.sha256", "fetch-log.jsonl", "run.json"):
            self.assertTrue((self.run / name).is_file(), name)

    def test_ipv6_forms_that_carry_ipv4_are_refused(self):  # F4
        for ip in ("64:ff9b::a9fe:a9fe", "64:ff9b::7f00:1", "64:ff9b:1::1", "::7f00:1", "::a9fe:a9fe"):
            with self.subTest(ip=ip):
                self.assertFalse(F.is_public(ip))
        self.fetch("https://nat64.example/page")
        self.assertEqual(self.status("https://nat64.example/page"), "error:host-not-public")
        self.assertEqual(self.dialled, [])

    def test_the_log_has_every_attempt_with_the_run_id(self):  # F5
        (self.run / "run.json").write_text(json.dumps({"run_id": "r-1"}), encoding="utf-8")
        self.fetch("https://a.example/page", "http://a.example/x", "https://evil.example/", "https://b.example/secret",
                   "https://a.example/forbidden")
        log = [json.loads(l) for l in (self.run / "fetch-log.jsonl").read_text(encoding="utf-8").splitlines()]
        self.assertTrue(all(row["run_id"] == "r-1" for row in log))
        self.assertEqual([(r["status"], r["ip"]) for r in log if r["url"] == "https://a.example/forbidden"], [(403, PUBLIC)])
        refused = {(row["url"], row["status"], row["ip"]) for row in log if row["ip"] is None}
        self.assertEqual(refused, {("http://a.example/x", "error:scheme-not-https", None),
                                   ("https://evil.example/", "error:host-not-public", None),
                                   ("https://b.example/secret", "error:robots-disallow", None)})

    def test_every_body_received_is_kept(self):
        self.fetch("https://a.example/moved", "https://a.example/forbidden")
        bodies = {p.name for p in (self.run / "http-bodies").iterdir()}
        for body in (b"no robots", b"moved here", b"no", PAGE):
            self.assertIn(hashlib.sha256(body).hexdigest(), bodies, body)

    def test_a_refused_redirect_target_is_recorded(self):
        self.fetch("https://a.example/to-evil")
        self.assertEqual(self.cache()["https://a.example/to-evil"]["redirect"], "https://evil.example/page")

    def test_port_443_only_and_no_credentials(self):
        self.fetch("https://a.example:8443/page", "https://user:pass@a.example/page", "https://a.example:443/page")
        self.assertEqual(self.status("https://a.example:8443/page"), "error:port-not-allowed")
        self.assertEqual(self.status("https://user:pass@a.example/page"), "error:credentials-in-url")
        self.assertEqual(self.status("https://a.example:443/page"), 200)
        self.assertEqual({ip for ip, _p, _h in self.dialled}, {PUBLIC})

    def test_every_vetted_address_is_tried_in_order(self):
        self.refuse_dial = {OTHER_PUBLIC}
        self.assertEqual(self.fetcher.get("https://two.example/page")["status"], 200)
        self.assertEqual([ip for ip, _p, h in self.dialled if h == "two.example"][:2], [OTHER_PUBLIC, PUBLIC])

    def test_the_resolver_order_is_kept(self):
        from unittest import mock
        infos = [(socket.AF_INET6, 1, 6, "", ("2001:db8::1", 443, 0, 0)), (socket.AF_INET, 1, 6, "", ("93.184.216.34", 443)),
                 (socket.AF_INET6, 1, 6, "", ("2001:db8::1", 443, 0, 0))]
        with mock.patch.object(F.socket, "getaddrinfo", return_value=infos):
            self.assertEqual(F.Fetcher._resolve("x.example"), ["2001:db8::1", "93.184.216.34"])

    def test_a_social_source_is_not_supported_in_v1(self):  # blind QA: "social: refused platform-not-supported"
        self.fetch({"social_profile": "https://x.com/onedroid"})
        self.assertEqual(self.status("social:https://x.com/onedroid"), "error:platform-not-supported")
        self.assertEqual(self.dialled, [])

    def test_every_source_refused_is_no_sources(self):  # blind QA: "If every source was refused → NO_SOURCES"
        import subprocess as sp
        import sys
        (self.run / "sources.json").write_text(json.dumps([{"url": "http://localhost/"}, {"url": "https://127.0.0.1/"}]),
                                               encoding="utf-8")
        done = sp.run([sys.executable, "-I", "-B", F.__file__, str(self.run), str(self.run / "sources.json")],
                      capture_output=True, text=True, timeout=60)
        self.assertEqual(done.returncode, 1, done.stdout + done.stderr)
        self.assertEqual(json.loads(done.stdout)["error"], "NO_SOURCES")
        self.assertTrue((self.run / "http-cache.json").is_file())
        self.assertTrue(F.all_refused({"a": {"status": "error:x"}}))
        self.assertFalse(F.all_refused({"a": {"status": "error:x"}, "b": {"status": 404}}))

    def test_a_long_host_keeps_the_name_short(self):
        name = F.snapshot_name("h" * 250 + ".example", "/" + "p" * 200, "html", set())
        self.assertLessEqual(len(name.encode()), 200)


class RoundNine(Fixture):
    """argus-claims-qa/mutation-build round 9: behaviour the earlier tests left unpinned (survivors-9-compact.txt)."""

    def statuses(self, *urls):
        return {url: self.fetcher.get(url)["status"] for url in urls}

    def log(self):
        return [json.loads(l) for l in (self.run / "fetch-log.jsonl").read_text(encoding="utf-8").splitlines()]

    def test_the_refused_ranges_are_the_specs(self):  # and the block, listed here independently of fetch.py
        self.assertEqual(set(F.REFUSED), {ipaddress.ip_network(n) for n in (
            "0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "168.63.129.16/32",
            "172.16.0.0/12", "192.168.0.0/16", "224.0.0.0/4", "::1/128", "fc00::/7", "fe80::/10", "::ffff:0:0/96",
            "::/96", "64:ff9b::/96", "64:ff9b:1::/48")})
        self.assertEqual(len(F.REFUSED), 16)
        self.assertIs(F.is_public("not-an-ip"), False)

    def test_every_redirect_status_is_followed_and_no_other(self):
        for code in (301, 302, 303, 307, 308):
            with self.subTest(code=code):
                got = self.fetcher.get(f"https://a.example/r{code}")
                self.assertEqual((got["status"], got["final_url"]), (200, "https://a.example/page"))
        for code in (300, 304):
            with self.subTest(code=code):
                self.assertEqual(self.fetcher.get(f"https://a.example/r{code}")["status"], code)
        self.assertEqual(self.fetcher.get("https://a.example/located")["final_url"], "https://a.example/located")

    def test_extensions(self):
        for ctype, ext in (("application/xhtml+xml; charset=utf-8", "html"), ("text/html", "html"),
                           ("application/json", "json"), ("application/rss+xml", "xml"), ("text/markdown", "md"),
                           ("text/plain", "txt"), ("", "txt"), (None, "txt")):
            with self.subTest(ctype=ctype):
                self.assertEqual(F.extension(ctype), ext)

    def test_snapshot_names(self):
        taken = {"h.example-page.html", "h.example-page-2.html"}
        self.assertEqual(F.snapshot_name("h.example", "/page", "html", taken), "h.example-page-3.html")
        self.assertIn("h.example-page-3.html", taken)
        self.assertEqual(F.snapshot_name("h" * 120, "/p", "html", set()), "h" * 100 + "-p.html")
        self.assertEqual(F.slug("/a#b"), "a")

    def test_robots_edge_cases(self):
        self.names["robots-loop.example"] = [PUBLIC]
        self.assertEqual(self.statuses(
            "https://ua-share.example/page", "https://nocolon.example/page", "https://early-rule.example/page",
            "https://tie-reverse.example/page", "https://short-allow.example/page", "https://comment.example/page",
            "https://version.example/page", "https://latin.example/page", "https://r300.example/page",
            "https://r400.example/page", "https://robots-loop.example/page"), {
            "https://ua-share.example/page": "error:robots-disallow",  # one group, two agents
            "https://nocolon.example/page": "error:robots-disallow",  # a line without ':' is no group start
            "https://early-rule.example/page": 200,  # a rule before any group is ignored
            "https://tie-reverse.example/page": 200,  # a tie is Allow, whatever the order
            "https://short-allow.example/page": "error:robots-disallow",  # a shorter Allow later doesn't win
            "https://comment.example/page": "error:robots-disallow",  # comments are cut
            "https://version.example/page": "error:robots-disallow",  # the product token, not its version
            "https://latin.example/page": "error:robots-disallow",  # bytes that aren't UTF-8 are read anyway
            "https://r300.example/page": "error:robots-unavailable",  # 300 is not 2xx
            "https://r400.example/page": 200,  # 400 is 4xx: no rules
            "https://robots-loop.example/page": 200})  # more redirects than the guard follows: no rules
        self.assertTrue(F.robots_allow(F.robots_rules("User-agent: *\nDisallow: /\n", "ArgusClaims"), "/robots.txt"))

    def test_a_host_that_changes_its_answer_for_robots_is_reported_as_itself(self):  # DNS rebinding between the two
        calls = {}

        def resolver(host):
            calls[host] = calls.get(host, 0) + 1
            if calls[host] == 1:
                return [PUBLIC]
            if host == "gone.example":
                raise socket.gaierror("gone")
            return [PRIVATE]
        fetcher = F.Fetcher(resolver=resolver, connector=lambda *a: socket.create_connection(("127.0.0.1", self.port)),
                            timeout=1.0)
        self.assertEqual(fetcher.get("https://flip.example/page")["status"], "error:host-not-public")
        self.assertEqual(fetcher.get("https://gone.example/page")["status"], "error:host-not-found")

    def test_the_resolver_failing_is_host_not_found(self):
        for failure in (UnicodeError("label too long"), ValueError("bad"), None):
            def resolver(host, failure=failure):
                if failure is None:
                    return []
                raise failure
            with self.subTest(failure=failure):
                fetcher = F.Fetcher(resolver=resolver, connector=lambda *a: self.fail("dialled"), timeout=1.0)
                self.assertEqual(fetcher.get("https://a.example/page")["status"], "error:host-not-found")

    def test_dial_failures(self):
        def fetcher(fail):
            def connector(ip, port, host, timeout):
                self.dialled.append((ip, timeout))
                raise fail(ip)
            made = F.Fetcher(resolver=lambda h: [OTHER_PUBLIC, PUBLIC], connector=connector, timeout=1.0)
            made.robots["a.example"] = []  # the page's own dial, not robots.txt's (a robots timeout is robots-unavailable)
            return made
        self.assertEqual(fetcher(lambda ip: ConnectionRefusedError()).get("https://a.example/page")["status"],
                         "error:connect-failed")
        self.assertEqual(fetcher(lambda ip: socket.timeout()).get("https://a.example/page")["status"], "error:timeout")
        last = fetcher(lambda ip: socket.timeout() if ip == OTHER_PUBLIC else ConnectionRefusedError())
        self.assertEqual(last.get("https://a.example/page")["status"], "error:connect-failed")  # the last address's
        self.assertTrue(all(0 < t <= 1.0 for _ip, t in self.dialled), self.dialled)

    def test_no_address_is_dialled_after_the_deadline(self):
        dialled = []

        def connector(ip, port, host, timeout):
            dialled.append(ip)
            time.sleep(timeout + 0.1)
            raise ConnectionRefusedError()
        fetcher = F.Fetcher(resolver=lambda h: [OTHER_PUBLIC, PUBLIC], connector=connector, timeout=0.5)
        fetcher.robots["a.example"] = []
        self.assertEqual(fetcher.get("https://a.example/page")["status"], "error:timeout")
        self.assertEqual(dialled, [OTHER_PUBLIC])

    def test_a_read_that_times_out_is_a_timeout(self):
        def connector(ip, port, host, timeout):
            sock = socket.create_connection(("127.0.0.1", self.port))
            sock.settimeout(0.2)  # the socket's own timeout, well before the 1 s deadline
            return sock
        fetcher = F.Fetcher(resolver=lambda h: [PUBLIC], connector=connector, timeout=1.0)
        fetcher.robots["a.example"] = []
        started = time.monotonic()
        self.assertEqual(fetcher.get("https://a.example/slow")["status"], "error:timeout")
        self.assertLess(time.monotonic() - started, 0.9)

    def test_sizes_at_and_over_the_limit(self):
        started = time.monotonic()
        self.assertEqual(self.statuses("https://a.example/big-slow", "https://a.example/exact",
                                       "https://a.example/no-length-big"),
                         {"https://a.example/big-slow": "error:too-large", "https://a.example/exact": 200,
                          "https://a.example/no-length-big": "error:too-large"})
        self.assertLess(time.monotonic() - started, 1.5)  # a declared size over the cap is refused before the body

    def test_answers_that_break_http_are_bad_responses(self):
        self.assertEqual(self.statuses("https://a.example/garbage", "https://a.example/badchunk",
                                       "https://a.example/reset"),
                         dict.fromkeys(("https://a.example/garbage", "https://a.example/badchunk",
                                        "https://a.example/reset"), "error:bad-response"))

    def test_the_result_and_the_request(self):
        got = self.fetcher.get("https://a.example")
        self.assertEqual((got["status"], got["body"]), (200, b"<html>home</html>"))  # no path is "/"
        keys = {"url", "final_url", "status", "body", "content_type", "headers"}  # headers since 2b
        self.assertEqual(set(got), keys)
        self.assertEqual(set(self.fetcher.get("https://evil.example/")), keys)
        self.assertEqual(set(self.fetcher.get("https://a.example/to-evil")), keys | {"redirect"})
        sent = [h for p, h in HEADERS if p == "/"][-1]
        self.assertEqual((sent["User-Agent"], sent["Accept-Encoding"], sent["Accept"], sent["Connection"]),
                         (F.USER_AGENT, "identity", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8",
                          "close"))

    def test_the_defaults(self):
        fetcher = F.Fetcher(resolver=lambda h: [PUBLIC])
        self.assertEqual((fetcher.timeout, fetcher.max_bytes), (20.0, 10 * 1024 * 1024))
        self.assertEqual((fetcher.ssl_context.verify_mode, fetcher.ssl_context.check_hostname), (ssl.CERT_REQUIRED, True))
        from unittest import mock
        with mock.patch.object(F, "tls_connect", return_value="a socket") as tls:
            self.assertEqual(fetcher._tls(PUBLIC, 443, "a.example", 5.0), "a socket")
        tls.assert_called_once_with(PUBLIC, 443, "a.example", 5.0, context=fetcher.ssl_context)

    def test_a_failed_dial_is_logged_with_no_address(self):
        self.refuse_dial = {PUBLIC}
        self.fetch("https://a.example/page")
        rows = [r for r in self.log() if r["url"] == "https://a.example/robots.txt"]
        self.assertEqual([(r["status"], r["ip"]) for r in rows], [("error:connect-failed", None)])
        self.assertEqual(set(rows[0]), {"run_id", "url", "host", "ip", "status", "bytes", "ms"})

    def test_an_answer_that_breaks_mid_way(self):
        class Broken:  # a connection whose answer can't be read: TLS that fails after the handshake, or worse
            def __init__(self, error):
                self.error = error

            def sendall(self, data):
                pass

            def makefile(self, mode):
                return self

            def readline(self, *a):
                raise self.error

            read = readinto = readline

            def shutdown(self, how):
                pass

            def close(self):
                pass

            flush = close
        for error, code in ((ssl.SSLError("decryption failed or bad record mac"), "error:tls-error"),
                            (ValueError("unreadable"), "error:bad-response")):
            with self.subTest(code=code):
                fetcher = F.Fetcher(resolver=lambda h: [PUBLIC], connector=lambda *a, e=error: Broken(e), timeout=1.0)
                fetcher.robots["a.example"] = []
                self.assertEqual(fetcher.get("https://a.example/page")["status"], code)

    def test_credentials_of_either_kind(self):
        self.assertEqual(self.statuses("https://user@a.example/page", "https://:pw@a.example/page"),
                         dict.fromkeys(("https://user@a.example/page", "https://:pw@a.example/page"),
                                       "error:credentials-in-url"))

    def test_only_a_redirect_to_a_sign_in_is_not_public(self):
        self.assertEqual(self.statuses("https://a.example/docs/login", "https://a.example/go-sso"),
                         {"https://a.example/docs/login": 200, "https://a.example/go-sso": "error:not-public"})

    def test_log_lines(self):
        (self.run / "run.json").write_text(json.dumps({"run_id": "r-1"}), encoding="utf-8")
        self.fetch("https://a.example/pause", "https://a.example/big", "http://a.example/x", "https://a.example:99999/")
        rows = self.log()
        keys = {"run_id", "url", "host", "ip", "status", "bytes", "ms"}
        self.assertTrue(all(set(r) == keys for r in rows), rows)
        pause = [r for r in rows if r["url"] == "https://a.example/pause"]
        self.assertEqual(len(pause), 1)
        self.assertTrue(250 <= pause[0]["ms"] < 2000, pause)
        big = [r for r in rows if r["url"] == "https://a.example/big"]
        self.assertEqual([(r["status"], r["bytes"], r["ip"]) for r in big], [("error:too-large", 0, PUBLIC)])
        self.assertEqual([(r["host"], r["ip"], r["bytes"], r["ms"]) for r in rows if r["url"] == "http://a.example/x"],
                         [("a.example", None, 0, 0)])
        self.assertEqual([r["host"] for r in rows if r["url"] == "https://a.example:99999/"], [None])

    def test_the_written_files_are_byte_stable(self):
        (self.run / "run.json").write_text(json.dumps({"run_id": "r-é", "hosts": ["old.example"]}), encoding="utf-8")
        self.fetch("https://a.example/page", "https://a.example/data")
        text = (self.run / "http-cache.json").read_text(encoding="utf-8")
        self.assertEqual(text, json.dumps(json.loads(text), indent=1, sort_keys=True) + "\n")
        self.assertLess(text.index("/data"), text.index("/page"))
        meta = (self.run / "run.json").read_text(encoding="utf-8")
        fetched_at = json.loads(meta)["fetched_at"]  # adds it
        self.assertEqual(meta, json.dumps({"run_id": "r-é", "hosts": ["a.example", "old.example"],
                                           "fetched_at": fetched_at}, indent=1, ensure_ascii=False) + "\n")
        for line in (self.run / "fetch-log.jsonl").read_text(encoding="utf-8").splitlines():
            self.assertEqual(line, json.dumps(json.loads(line), sort_keys=True))

    def test_a_second_call_logs_only_its_own_attempts(self):
        self.fetch("https://a.example/page")
        self.fetch("https://a.example/data")
        self.assertEqual([r["url"] for r in self.log() if r["url"].endswith(("/page", "/data"))],
                         ["https://a.example/page", "https://a.example/data"])

    def test_odd_sources(self):
        run = self.run / "new" / "deeper"  # a run folder that doesn't exist yet
        cache = F.fetch_sources(run, [{"url": "https://[::1/"}, {"b": 1, "a": 2}, {"url": "https://a.example/page"}],
                                self.fetcher)
        self.assertEqual(cache["https://[::1/"], {"status": "error:bad-url"})
        self.assertEqual(cache['{"a": 2, "b": 1}'], {"status": "error:bad-source"})
        self.assertEqual(cache["https://a.example/page"]["status"], 200)

    def test_the_command_line(self):
        from unittest import mock
        import contextlib
        import io
        made = []

        def factory(**kw):
            made.append(kw)
            return self.fetcher
        for sources, code, printed in (
                ([{"url": "https://a.example/page"}, {"url": "http://a.example/x"}], 0, {"fetched": 1, "refused": 1}),
                ([{"url": "http://a.example/y"}], 1, {"error": "NO_SOURCES", "fetched": 0, "refused": 1})):
            with self.subTest(code=code):
                run = self.run / f"cli-{code}"
                run.mkdir()
                (run / "sources.json").write_text(json.dumps(sources), encoding="utf-8")
                out = io.StringIO()
                with mock.patch.object(F, "Fetcher", factory), contextlib.redirect_stdout(out):
                    self.assertEqual(F.main([str(run), str(run / "sources.json"), "--extra-blocked", "20.0.0.0/8"]), code)
                self.assertEqual(json.loads(out.getvalue()), printed)
        self.assertEqual(made, [{"extra_blocked": ["20.0.0.0/8"]}] * 2)


class FetchedAt(Fixture):
    """: fetch sets run.json fetched_at (UTC, YYYY-MM-DDTHH:MM:SSZ) to when the fetch began, once."""
    PATTERN = r"\A\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ\Z"

    @staticmethod
    def utc(seconds):
        return time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime(seconds))

    def meta(self):
        return json.loads((self.run / "run.json").read_text(encoding="utf-8"))

    def test_absent_is_set_to_when_the_fetch_began(self):
        calls = []
        real = self.fetcher.get

        def get(url, **kw):
            calls.append(time.time())
            return real(url, **kw)
        self.fetcher.get = get
        start = time.time()
        self.fetch("https://a.example/page")
        end = time.time()
        value = self.meta()["fetched_at"]
        self.assertRegex(value, self.PATTERN)
        self.assertTrue(self.utc(int(start)) <= value <= self.utc(int(end)), (start, value, end))
        self.assertLessEqual(value, self.utc(int(calls[0])))  # set before the first request, not after

    def test_without_a_run_json_too(self):
        self.fetch({"social_profile": "https://x.com/a"})
        self.assertRegex(self.meta()["fetched_at"], self.PATTERN)

    def test_a_later_fetch_keeps_the_first_value(self):
        (self.run / "run.json").write_text(json.dumps({"run_id": "r", "fetched_at": "2026-10-28T17:30:00Z"}),
                                           encoding="utf-8")
        self.fetch("https://a.example/page")
        self.fetch("https://a.example/data")
        self.assertEqual(self.meta()["fetched_at"], "2026-10-28T17:30:00Z")

    def test_null_or_empty_counts_as_absent(self):  # review 13: merge would date the report "None"
        for value in (None, ""):
            with self.subTest(value=value):
                (self.run / "run.json").write_text(json.dumps({"run_id": "r", "fetched_at": value}),
                                                   encoding="utf-8")
                self.fetch({"social_profile": "https://x.com/a"})
                self.assertRegex(self.meta()["fetched_at"], self.PATTERN)

    def test_a_source_utf8_cannot_hold_is_a_bad_source(self):  # review 13 round 2 #01
        (self.run / "run.json").write_text(json.dumps({"run_id": "r", "publisher": "P"}), encoding="utf-8")
        source = {"url": "http://\ud800.example/"}
        self.fetch(source)
        self.assertEqual(self.cache()[json.dumps(source, sort_keys=True)]["status"], "error:bad-source")
        meta = self.meta()
        self.assertEqual((meta["run_id"], meta["publisher"], meta["hosts"]), ("r", "P", []))
        self.assertEqual(self.dialled, [])

    def test_run_json_is_never_emptied_by_a_write_that_fails(self):  # encoded before the file is rewritten
        before = b'{"run_id": "r", "note": "\\ud800"}'
        (self.run / "run.json").write_bytes(before)
        with self.assertRaises(UnicodeEncodeError):
            self.fetch({"social_profile": "https://x.com/a"})
        self.assertEqual((self.run / "run.json").read_bytes(), before)

    def test_utc_whatever_the_local_zone(self):  # QA breakage F03: localtime written with a Z
        import subprocess as sp
        import sys
        env = {**os.environ, "TZ": "UTC-14"}  # POSIX notation for UTC+14; needs no zone files
        probe = sp.run([sys.executable, "-I", "-c", "import time; print(time.localtime().tm_hour - time.gmtime().tm_hour)"],
                       capture_output=True, text=True, env=env, timeout=60)
        self.assertIn(int(probe.stdout), (14, -10))  # the zone really is in force, or the test proves nothing
        src = self.run / "s.json"
        src.write_text(json.dumps([{"url": "http://localhost/"}]), encoding="utf-8")
        start = time.time()
        sp.run([sys.executable, "-I", "-B", F.__file__, str(self.run), str(src)], capture_output=True, env=env,
               timeout=60)
        end = time.time()
        self.assertTrue(self.utc(int(start)) <= self.meta()["fetched_at"] <= self.utc(int(end)))

    def test_a_repo_member_name_that_isnt_utf8_is_shown_not_fatal(self):  # review 13 round 3 #01
        import io
        import tarfile
        buf = io.BytesIO()
        with tarfile.open(fileobj=buf, mode="w:gz", format=tarfile.GNU_FORMAT, encoding="utf-8",
                          errors="surrogateescape") as tar:
            top = tarfile.TarInfo("top")
            top.type = tarfile.DIRTYPE
            tar.addfile(top)
            link = tarfile.TarInfo("top/link-\udcff")
            link.type, link.linkname = tarfile.SYMTYPE, "x"
            tar.addfile(link)
        tree = F.extract_tarball(buf.getvalue(), self.run / "repo")
        self.assertEqual(tree["skipped"], [{"path": "top/link-\\xff", "why": "symlink"}])
        json.dumps(tree, ensure_ascii=False).encode("utf-8")  # run.json can hold it

    def test_shown_names(self):  # mutation 23: both branches of _shown
        bs = chr(92)
        self.assertEqual(F._shown("plain/" + chr(0xE9) + ".md"), "plain/" + chr(0xE9) + ".md")
        self.assertEqual(F._shown("f-" + chr(0xDCFF)), "f-" + bs + "xff")  # a byte tarfile escaped
        self.assertEqual(F._shown("a" + chr(0xD800) + "b"), "a" + bs + "ud800b")  # a surrogate that isn't a byte

    def test_a_repo_file_whose_name_isnt_utf8_is_skipped(self):  # review 13 round 4 #01: check can't hold it
        import io
        import tarfile
        buf = io.BytesIO()
        with tarfile.open(fileobj=buf, mode="w:gz", format=tarfile.GNU_FORMAT, encoding="utf-8",
                          errors="surrogateescape") as tar:
            top = tarfile.TarInfo("top")
            top.type = tarfile.DIRTYPE
            tar.addfile(top)
            for name, body in (("top/ok.txt", b"ok\n"), ("top/f-\udcff.txt", b"bad\n")):
                info = tarfile.TarInfo(name)
                info.size = len(body)
                tar.addfile(info, io.BytesIO(body))
        tree = F.extract_tarball(buf.getvalue(), self.run / "repo")
        self.assertEqual(tree["skipped"], [{"path": "top/f-\\xff.txt", "why": "name-not-utf8"}])
        self.assertEqual(tree["files"], 1)
        self.assertEqual(sorted(os.listdir(os.fsencode(self.run / "repo"))), [b"ok.txt"])

    def test_run_json_is_replaced_whole_never_rewritten_in_place(self):  # review 13 round 3 #04
        from unittest import mock
        (self.run / "run.json").write_text(json.dumps({"run_id": "r"}), encoding="utf-8")
        before = (self.run / "run.json").read_bytes()
        real, seen = os.replace, []

        def replace(src, dst):
            seen.append((pathlib.Path(dst).name, json.loads(pathlib.Path(src).read_text(encoding="utf-8"))["run_id"]))
            return real(src, dst)
        with mock.patch.object(F.os, "replace", side_effect=replace):
            self.fetch({"social_profile": "https://x.com/a"})
        self.assertEqual(seen, [("run.json", "r")])  # a complete file took run.json's place
        with mock.patch.object(F.os, "replace", side_effect=OSError(27, "File too large")):
            with self.assertRaises(OSError):
                self.fetch({"social_profile": "https://x.com/b"})
        self.assertEqual(json.loads((self.run / "run.json").read_text(encoding="utf-8"))["run_id"], "r")
        self.assertEqual([p.name for p in self.run.iterdir() if p.name.startswith(".run.json")], [])
        self.assertNotEqual(before, (self.run / "run.json").read_bytes())  # the first fetch did write it

    def test_a_second_fetch_keeps_what_the_first_set(self):
        self.fetch("https://a.example/page")
        first = self.meta()["fetched_at"]
        time.sleep(1.1)
        self.fetch("https://a.example/data")
        self.assertEqual(self.meta()["fetched_at"], first)

    def test_it_is_written_also_when_the_fetch_raises(self):
        def get(url):
            raise RuntimeError("broken")
        self.fetcher.get = get
        with self.assertRaises(RuntimeError):
            self.fetch("https://a.example/page")
        self.assertRegex(self.meta()["fetched_at"], self.PATTERN)


class Tls(unittest.TestCase):
    """The production connector: TCP to the vetted address, TLS verified against the host name."""

    @classmethod
    def setUpClass(cls):
        cls.tmp = tempfile.TemporaryDirectory()
        d = pathlib.Path(cls.tmp.name)
        subprocess.run(["openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "1", "-subj", "/CN=a.example",
                        "-addext", "subjectAltName=DNS:a.example", "-keyout", str(d / "key.pem"), "-out", str(d / "cert.pem")],
                       check=True, capture_output=True)
        cls.server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
        ctx.load_cert_chain(d / "cert.pem", d / "key.pem")
        cls.server.socket = ctx.wrap_socket(cls.server.socket, server_side=True)
        cls.port = cls.server.server_address[1]
        threading.Thread(target=cls.server.serve_forever, daemon=True).start()
        cls.client = ssl.create_default_context(cafile=str(d / "cert.pem"))

    @classmethod
    def tearDownClass(cls):
        cls.server.shutdown()
        cls.tmp.cleanup()

    def fetcher(self):
        # The guard sees a public address; the production TLS connector is then pointed at the local server.
        def connector(ip, port, host, timeout):
            self.assertEqual(ip, PUBLIC)
            return F.tls_connect("127.0.0.1", self.port, host, timeout, context=self.client)
        return F.Fetcher(resolver=lambda host: [PUBLIC], connector=connector, timeout=2.0)

    def test_a_verified_handshake_fetches(self):
        result = self.fetcher().get("https://a.example/page")
        self.assertEqual((result["status"], result["body"]), (200, PAGE))

    def test_a_certificate_for_another_name_is_refused(self):
        result = self.fetcher().get("https://b.example/page")
        self.assertEqual(result["status"], "error:tls-error")

    def test_the_default_connector_is_the_tls_one(self):
        fetcher = F.Fetcher(resolver=lambda host: [PUBLIC])
        self.assertEqual(fetcher.connector, fetcher._tls)


if __name__ == "__main__":
    unittest.main()
