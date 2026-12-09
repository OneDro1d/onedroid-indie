#!/usr/bin/env python3
# SPDX-License-Identifier: Apache-2.0
# SPDX-License-Identifier: Apache-2.0
# SPDX-License-Identifier: Apache-2.0
# SPDX-License-Identifier: Apache-2.0
"""The fetch stage in the tool, through one egress guard (D-05, D-17, D-19).

    python3 -I fetch.py <run_dir> <sources.json> [--extra-blocked CIDR ...]

<sources.json> is the request's source list: [{"url": "https://…"} | {"github_repo": "owner/repo@ref"} |
{"social_profile": "https://…"} | {"file": "<absolute path>"}, …]. A file source is one local text file (10 MB at most,
UTF-8, no NUL): sources/local-<name>.<ext>, cached under file:// and its path with spaces as %20, host "local". Exit 1 with {"error": "NO_SOURCES"} when every source was refused.

The guard: https on port 443 only, no credentials in the URL; every address the host resolves to must be global and
outside the refused ranges (the IPv6 forms that carry an IPv4 address included) and any configured CIDRs; the vetted
addresses are dialled in the resolver's order and TLS is verified against the host name; at most 3 redirects, each
checked again from the start; 10 MB per response and 20 s from connect to the last byte, whatever the server does;
robots.txt for ArgusClaims, read by an RFC 9309 parser. Writes sources/<file>, http-bodies/<sha256> (every body
received), sources.sha256, http-cache.json (the harness's format), fetch-log.jsonl (every attempt) and run.json "hosts",
also when something breaks. One github_repo source per run: GitHub's metadata to sources/github-repo.json, the commit of
the ref, the archive at that commit extracted to repo/ with caps, the root README copied, run.json "repo_commit". A
stored response is never fetched again. Stdlib only.
"""
import argparse
import errno
import gzip
import hashlib
import http.client
import io
import ipaddress
import json
import os
import pathlib
import re
import shutil
import socket
import ssl
import sys
import tarfile
import threading
import time
import urllib.parse
import zlib

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import jsonlimit as JL  # noqa: E402
import containment as CT  # noqa: E402

USER_AGENT = "Mozilla/5.0 (compatible; ArgusClaims/1.0; +https://onedroid.ai/evidence/method)"
ROBOTS_AGENT = "ArgusClaims"
MAX_REDIRECTS = 3
REDIRECTS = {301, 302, 303, 307, 308}
REFUSED = tuple(ipaddress.ip_network(n) for n in (
    "0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "168.63.129.16/32", "172.16.0.0/12",
    "192.168.0.0/16", "224.0.0.0/4", "::1/128", "fc00::/7", "fe80::/10",
    # IPv6 forms that carry an IPv4 address: mapped, compatible, NAT64 (a NAT64 network routes them to internal IPv4)
    "::ffff:0:0/96", "::/96", "64:ff9b::/96", "64:ff9b:1::/48"))
TEXT = re.compile(r"^\s*(text/[^;\s]+|application/(json|xml|xhtml\+xml|[^;\s]+\+json|[^;\s]+\+xml))\s*(;|$)", re.I)
# A script is not a page: its content is not read (as a page's <script> is not), whichever type the server names it by,
# so text/javascript is refused as application/javascript is. A script file to audit is given as a file source.
SCRIPT = re.compile(r"^\s*(text|application)/(x-)?(javascript|ecmascript|jscript|livescript)\s*(;|$)", re.I)
EXTENSIONS = (("xhtml", "html"), ("html", "html"), ("json", "json"), ("xml", "xml"), ("markdown", "md"))
SIGN_IN = re.compile(r"(^|[/_.-])(login|log-in|signin|sign-in|sso)([/_.?-]|$)", re.I)
HOST_REFUSALS = {f"error:{code}" for code in ("tls-error", "host-not-found", "host-not-public", "connect-failed")}
ROBOTS_NO_RULES = {"error:not-public", "error:too-many-redirects"}  # 401/403, too many redirects: as 4xx (RFC 9309)
ACCEPT = "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8"
SOURCE_KINDS = ("url", "github_repo", "social_profile", "file")
# file sources: one local text file, by absolute path
FILE_MAX_BYTES = 10 * 1024 * 1024
FILE_HOST = "local"
FILE_EXTENSIONS = {".html": "html", ".htm": "html", ".xhtml": "html", ".json": "json", ".xml": "xml", ".md": "md",
                   ".markdown": "md"}
# github_repo sources ("github_repo sources (2b)")
REPO_FORM = re.compile(r"(?P<owner>[A-Za-z0-9][A-Za-z0-9-]{0,38})/(?P<repo>[A-Za-z0-9._-]{1,100})"
                       r"(?:@(?P<ref>[A-Za-z0-9._/-]{1,200}))?")
REF_FORM = re.compile(r"[A-Za-z0-9._/-]{1,200}")
COMMIT_FORM = re.compile(r"[0-9a-f]{40}(?:[0-9a-f]{24})?")
README = re.compile(r"readme(\.(md|markdown|rst|txt|adoc))?", re.I)
REPO_MAX_COMPRESSED, REPO_MAX_STREAM = 50 * 1024 * 1024, 256 * 1024 * 1024
REPO_MAX_BYTES, REPO_MAX_FILES, REPO_MAX_DIRS = 200 * 1024 * 1024, 20_000, 20_000
RATE_LIMIT_WAIT = 300  # seconds: a longer wait is a refusal
SKIPPED_LISTED = 100


def is_public(ip, extra=()):
    """A global address in none of the refused ranges or `extra`."""
    try:
        addr = ipaddress.ip_address(ip)
    except ValueError:
        return False
    networks = REFUSED + tuple(ipaddress.ip_network(n) for n in extra)
    return addr.is_global and not any(addr.version == n.version and addr in n for n in networks)


def slug(path):
    """The path part of a snapshot name: lowercased, other characters than a-z0-9 as one '-', 'index' when empty, 80 max."""
    path = path.split("?", 1)[0].split("#", 1)[0]
    s = re.sub(r"[^a-z0-9]+", "-", path.lower()).strip("-")[:80].strip("-")
    return s or "index"


def extension(content_type):
    lowered = (content_type or "").lower()
    return next((ext for key, ext in EXTENSIONS if key in lowered), "txt")


def snapshot_name(host, path, ext, taken):
    """sources/<host>-<slug>.<ext>, the host cut to 100 characters, -2, -3 … on a collision; recorded in `taken`."""
    base = f"{host[:100]}-{slug(path)}"
    name, n = f"{base}.{ext}", 1
    while name in taken:
        n += 1
        name = f"{base}-{n}.{ext}"
    taken.add(name)
    return name


def robots_rules(text, agent):
    """The (pattern, allow) rules RFC 9309 gives `agent` in a robots.txt: its own groups combined (product token, any
    case), else the '*' groups combined, else none."""
    groups, current, in_rules = [], None, False
    for raw in text.splitlines():
        line = raw.split("#", 1)[0].strip()
        key, sep, value = line.partition(":")
        key, value = key.strip().lower(), value.strip()
        if not sep:
            continue
        if key == "user-agent":
            if current is None or in_rules:
                current, in_rules = {"agents": set(), "rules": []}, False
                groups.append(current)
            token = value.split("/", 1)[0].split()[0].lower() if value.split() else ""
            current["agents"].add(token)
        elif key in ("allow", "disallow") and current is not None:
            in_rules = True
            if value:
                current["rules"].append((value, key == "allow"))
    mine = [r for g in groups if agent.lower() in g["agents"] for r in g["rules"]]
    if any(agent.lower() in g["agents"] for g in groups):
        return mine
    return [r for g in groups if "*" in g["agents"] for r in g["rules"]]


def _pattern(pattern):
    anchored = pattern.endswith("$")
    body = re.escape(pattern[:-1] if anchored else pattern).replace(r"\*", ".*")
    return re.compile(body + ("$" if anchored else ""))


def robots_allow(rules, target):
    """RFC 9309 matching of a path (and query): the longest matching rule wins, Allow on a tie; no match allows."""
    if target == "/robots.txt":
        return True
    best = None
    for pattern, allow in rules:
        if _pattern(pattern).match(target):
            if best is None or len(pattern) > best[0] or (len(pattern) == best[0] and allow):
                best = (len(pattern), allow)
    return True if best is None else best[1]


def tls_connect(ip, port, host, timeout, context=None):
    """TCP to the vetted address, then TLS verified against the host name (SNI and certificate)."""
    sock = socket.create_connection((ip, port), timeout=timeout)
    try:
        return (context or ssl.create_default_context()).wrap_socket(sock, server_hostname=host)
    except BaseException:
        sock.close()
        raise


ROBOTS_RETRY_SECONDS = 60  # a robots.txt read that failed is kept this long (time.monotonic), then read again


class _RobotsUnavailable(str):
    """The robots cache's entry for a failed robots.txt read: "error:robots-unavailable", stamped with when it failed."""

    def __new__(cls, at):
        made = super().__new__(cls, "error:robots-unavailable")
        made.at = at
        return made


class Refused(Exception):
    def __init__(self, code, logged=False):
        super().__init__(code)
        self.code, self.logged = code, logged


class Fetcher:
    """One per run: resolves, vets, reads robots.txt once per host, and fetches. `resolver` and `connector` are the two
    seams a test replaces; the defaults are the system resolver and tls_connect."""

    def __init__(self, resolver=None, connector=None, ssl_context=None, timeout=20.0, max_bytes=10 * 1024 * 1024,
                 extra_blocked=(), allowed_hosts=None):
        self.resolver = resolver or self._resolve
        self.ssl_context = ssl_context or ssl.create_default_context()
        self.connector = connector or self._tls
        self.timeout, self.max_bytes, self.extra = timeout, max_bytes, tuple(extra_blocked)
        # slice 2b, http_get: only the run's hosts, every redirect hop included (R-04.1); None = any public host
        self.allowed_hosts = None if allowed_hosts is None else frozenset(h.lower() for h in allowed_hosts)
        self.robots = {}
        self._robots_guard, self._robots_locks = threading.Lock(), {}  # one lock per host: robots.txt is read once
        self.log, self.bodies = [], []

    @staticmethod
    def _resolve(host):
        ips = []
        for info in socket.getaddrinfo(host, 443, type=socket.SOCK_STREAM):
            if info[4][0] not in ips:
                ips.append(info[4][0])  # the resolver's order (RFC 6724 preference), not a sort
        return ips

    def _tls(self, ip, port, host, timeout):
        return tls_connect(ip, port, host, timeout, context=self.ssl_context)

    def _vet(self, host):
        try:
            ips = list(self.resolver(host))
        except (OSError, UnicodeError, ValueError):
            raise Refused("host-not-found") from None
        if not ips:
            raise Refused("host-not-found")
        if not all(is_public(ip, self.extra) for ip in ips):
            raise Refused("host-not-public")
        return ips

    def _connect(self, ips, port, host, deadline):
        failure = "connect-failed"
        for ip in ips:
            remaining = deadline - time.monotonic()
            if remaining <= 0:
                raise Refused("timeout")
            try:
                return ip, self.connector(ip, port, host, remaining)
            except ssl.SSLError:
                raise Refused("tls-error") from None
            except (socket.timeout, TimeoutError):
                failure = "timeout"
            except OSError:
                failure = "connect-failed"
        raise Refused(failure)

    def _request(self, ips, port, host, target, max_bytes=None, accept=None):
        max_bytes = max_bytes or self.max_bytes
        started = time.monotonic()
        deadline = started + self.timeout
        entry = {"url": f"https://{host}{target}", "host": host, "ip": None}
        cut = threading.Event()
        timer = None
        try:
            entry["ip"], sock = self._connect(ips, port, host, deadline)

            def cut_off():  # the deadline is the whole response: a slow server is disconnected, whatever it sends
                cut.set()
                try:
                    sock.shutdown(socket.SHUT_RDWR)
                except OSError:
                    pass
            timer = threading.Timer(max(0.0, deadline - time.monotonic()), cut_off)
            timer.daemon = True
            timer.start()
            conn = http.client.HTTPSConnection(host, port, timeout=self.timeout)
            conn.sock = sock
            try:
                conn.request("GET", target, headers={"User-Agent": USER_AGENT, "Accept-Encoding": "identity",
                                                     "Accept": accept or ACCEPT, "Connection": "close"})
                resp = conn.getresponse()
                length = resp.getheader("Content-Length")
                if length and length.isdigit() and int(length) > max_bytes:
                    raise Refused("too-large")
                body = bytearray()
                while not cut.is_set():
                    chunk = resp.read1(65536)
                    if not chunk:
                        break
                    body += chunk
                    if len(body) > max_bytes:
                        raise Refused("too-large")
                if cut.is_set():
                    raise Refused("timeout")
                headers = {k.lower(): v for k, v in resp.getheaders()}
            except Refused:
                raise
            except ssl.SSLError:
                raise Refused("timeout" if cut.is_set() else "tls-error") from None
            except (socket.timeout, TimeoutError):
                raise Refused("timeout") from None
            except (http.client.HTTPException, OSError, ValueError):
                raise Refused("timeout" if cut.is_set() else "bad-response") from None
            finally:
                conn.close()
            self.bodies.append(bytes(body))
            entry.update(status=resp.status, bytes=len(body))
            return resp.status, headers, bytes(body)
        except Refused as refused:
            entry.update(status=f"error:{refused.code}", bytes=0)
            refused.logged = True
            raise
        finally:
            if timer is not None:
                timer.cancel()
            entry["ms"] = int((time.monotonic() - started) * 1000)
            self.log.append(entry)

    def _robots_allow(self, parts, target):
        host = parts.hostname
        if self._robots_stale(host):
            with self._robots_guard:
                lock = self._robots_locks.setdefault(host, threading.Lock())
            with lock:  # tools serve calls get from several threads: the first reads robots.txt, the rest wait
                if self._robots_stale(host):
                    self._read_robots(host)
        rules = self.robots[host]
        if isinstance(rules, str):
            raise Refused(rules[len("error:"):])
        if not robots_allow(rules, target):
            raise Refused("robots-disallow")

    def _robots_stale(self, host):
        """D-19 (amended 25 Nov, a review): what robots.txt said is kept for the run; a failure to read it only
        for ROBOTS_RETRY_SECONDS, then robots.txt is read again."""
        rules = self.robots.get(host)
        if rules is None:
            return True
        return isinstance(rules, _RobotsUnavailable) and time.monotonic() - rules.at >= ROBOTS_RETRY_SECONDS

    def _read_robots(self, host):
        got = self.get(f"https://{host}/robots.txt", robots=False)
        status = got["status"]
        if isinstance(status, int) and 200 <= status < 300:
            self.robots[host] = robots_rules(got["body"].decode("utf-8", "replace"), ROBOTS_AGENT)
        elif (isinstance(status, int) and 400 <= status < 500) or status in ROBOTS_NO_RULES:
            self.robots[host] = []
        elif status in HOST_REFUSALS:
            self.robots[host] = status  # the host itself is refused: say so, not "robots"
        else:
            # 5xx, timeout, unreadable: this call is refused (RFC 9309), kept ROBOTS_RETRY_SECONDS, not for the run
            self.robots[host] = _RobotsUnavailable(time.monotonic())

    def _check_url(self, url, hop):
        try:
            parts = urllib.parse.urlsplit(url)
            port = parts.port
        except ValueError:
            raise Refused("bad-url") from None
        if parts.scheme != "https" or not parts.hostname:
            raise Refused("scheme-not-https")
        if self.allowed_hosts is not None and parts.hostname not in self.allowed_hosts:
            raise Refused("host-not-allowed")
        if parts.username is not None or parts.password is not None:
            raise Refused("credentials-in-url")
        if (port or 443) != 443:
            raise Refused("port-not-allowed")
        if hop and SIGN_IN.search(parts.path):
            raise Refused("not-public")
        return parts

    def get(self, url, robots=True, max_bytes=None, accept=None):
        """{url, final_url, status (an int, or 'error:<code>'), body (bytes or None), content_type, headers (the last
        answer's, lowercased; {} when nothing answered), redirect?}. `max_bytes` and `accept` hold for this call only."""
        current, hop, headers = url, 0, {}
        try:
            while True:
                parts = self._check_url(current, hop)
                if hop > MAX_REDIRECTS:
                    raise Refused("too-many-redirects")
                ips = self._vet(parts.hostname)
                target = (parts.path or "/") + (f"?{parts.query}" if parts.query else "")
                if robots:
                    self._robots_allow(parts, target)
                status, headers, body = self._request(ips, 443, parts.hostname, target, max_bytes, accept)
                if status in REDIRECTS and headers.get("location"):
                    current, hop = urllib.parse.urljoin(current, headers["location"]), hop + 1
                    continue
                if status in (401, 403):
                    raise Refused("not-public", logged=True)  # the request itself is already in the log
                return {"url": url, "final_url": current, "status": status, "body": body,
                        "content_type": headers.get("content-type", ""), "headers": headers}
        except Refused as refused:
            if not refused.logged:
                self.log.append({"url": current, "host": urllib.parse.urlsplit(current).hostname if refused.code != "bad-url"
                                 else None, "ip": None, "status": f"error:{refused.code}", "bytes": 0, "ms": 0})
            result = {"url": url, "final_url": current, "status": f"error:{refused.code}", "body": None, "content_type": "",
                      "headers": headers}
            if hop:
                result["redirect"] = current
            return result


def cache_entry(url, got):
    """The harness's http-cache.json entry for one answer: {status, sha256, bytes, final_url?, redirect?}."""
    entry = {"status": got["status"]}
    if got["body"] is not None:
        entry.update(sha256=hashlib.sha256(got["body"]).hexdigest(), bytes=len(got["body"]))
    if got["final_url"] != url:
        entry["final_url"] = got["final_url"]
    if got.get("redirect"):
        entry["redirect"] = got["redirect"]
    return entry


def _ref_ok(ref):
    return bool(REF_FORM.fullmatch(ref)) and ".." not in ref and "//" not in ref and ref.strip("/") == ref


def parse_repo(text):
    """owner/repo[@ref] → (owner, repo, ref or None); anything else is refused bad-source."""
    m = REPO_FORM.fullmatch(text) if isinstance(text, str) else None
    if not m or m["repo"] in (".", "..") or (m["ref"] is not None and not _ref_ok(m["ref"])):
        raise Refused("bad-source")
    return m["owner"], m["repo"], m["ref"]


class _Capped:
    """A reader that refuses more than `cap` bytes: bounds the decompressed archive, whatever the members declare."""

    def __init__(self, raw, cap):
        self.raw, self.cap, self.seen = raw, cap, 0

    def read(self, n=-1):
        data = self.raw.read(n)
        self.seen += len(data)
        if self.seen > self.cap:
            raise Refused("repo-too-large")
        return data


def _drop(path):
    """Remove whatever is at path; a link is removed, never followed."""
    if path.is_symlink() or path.is_file():
        path.unlink()
    elif path.exists():
        shutil.rmtree(path)


def _shown(name):
    """A member name as text run.json can hold. git allows any bytes in a name, and tarfile decodes the ones that
    aren't UTF-8 to lone surrogates, so those are shown as \\xNN (review 13 round 3)."""
    try:
        raw = name.encode("utf-8", "surrogateescape")
    except UnicodeEncodeError:  # a surrogate that isn't an escaped byte
        return name.encode("utf-8", "backslashreplace").decode("utf-8")
    return raw.decode("utf-8", "backslashreplace")


def _kind(member):
    if member.isreg() or member.isdir():
        return None
    return ("symlink" if member.issym() else "hardlink" if member.islnk() else
            "device" if member.ischr() or member.isblk() else "fifo" if member.isfifo() else "other")


def extract_tarball(data, dest, stream_cap=REPO_MAX_STREAM, bytes_cap=REPO_MAX_BYTES, files_cap=REPO_MAX_FILES,
                    dirs_cap=REPO_MAX_DIRS):
    """Extract a GitHub tarball to dest, through dest.partial renamed when complete: the top directory dropped, regular
    files (0644) and directories only, everything else skipped and listed. Over a cap, unreadable or unwritable:
    refused, and nothing is left. Returns {files, bytes, skipped: [{path, why}]}."""
    dest = pathlib.Path(dest)
    partial = dest.with_name(dest.name + ".partial")
    _drop(partial)
    partial.mkdir()
    files = size = 0
    skipped, made = [], set()

    def make_dirs(parts):  # every directory counts, also the ones a file's path creates (review 7 G2)
        for i in range(1, len(parts) + 1):
            if parts[:i] not in made:
                made.add(parts[:i])
                if len(made) > dirs_cap:
                    raise Refused("repo-too-many-files")
        partial.joinpath(*parts).mkdir(parents=True, exist_ok=True)
    try:
        with tarfile.open(fileobj=_Capped(gzip.GzipFile(fileobj=io.BytesIO(data)), stream_cap), mode="r|") as tar:
            for member in tar:
                parts = member.name.split("/")
                rest = [p for p in parts[1:] if p not in ("", ".")]
                if member.name.startswith("/") or ".." in parts or (not rest and not member.isdir()):
                    skipped.append({"path": _shown(member.name), "why": "escapes"})
                    continue
                if not rest:
                    continue  # the top directory itself
                why = _kind(member)
                if why:
                    skipped.append({"path": _shown(member.name), "why": why})
                    continue
                if _shown(member.name) != member.name:  # not UTF-8 (git allows any bytes): the run's files can't
                    skipped.append({"path": _shown(member.name), "why": "name-not-utf8"})  # hold it (round 4)
                    continue
                try:
                    if member.isdir():
                        make_dirs(tuple(rest))
                        continue
                    if files + 1 > files_cap:
                        raise Refused("repo-too-many-files")
                    if size + member.size > bytes_cap:
                        raise Refused("repo-too-large")
                    make_dirs(tuple(rest[:-1]))
                    fd = os.open(partial.joinpath(*rest), os.O_WRONLY | os.O_CREAT | os.O_TRUNC | os.O_NOFOLLOW, 0o644)
                    with os.fdopen(fd, "wb") as out:
                        os.fchmod(out.fileno(), 0o644)
                        shutil.copyfileobj(tar.extractfile(member), out)
                    files, size = files + 1, size + member.size
                except (FileExistsError, NotADirectoryError, IsADirectoryError):
                    skipped.append({"path": _shown(member.name), "why": "path-conflict"})
                except OSError as error:  # the owner names the files: a name this file system can't hold is skipped
                    if error.errno != errno.ENAMETOOLONG:
                        raise
                    skipped.append({"path": _shown(member.name), "why": "name-too-long"})
    except Refused:
        _drop(partial)
        raise
    except (tarfile.TarError, gzip.BadGzipFile, EOFError, zlib.error):
        _drop(partial)
        raise Refused("bad-archive") from None
    except OSError:  # a write that failed for another reason: refused, never a half tree
        _drop(partial)
        raise Refused("repo-unwritable") from None
    _drop(dest)
    partial.rename(dest)
    return {"files": files, "bytes": size, "skipped": skipped}


def _rate_limit_wait(got, now):
    """Seconds GitHub asks us to wait when this answer is its rate limit, else None; unreadable → too long."""
    headers = got.get("headers") or {}
    if got["status"] not in ("error:not-public", 429):
        return None
    try:
        if "retry-after" in headers:
            return int(headers["retry-after"])
        if headers.get("x-ratelimit-remaining") == "0":
            return int(headers.get("x-ratelimit-reset", "")) - now
    except ValueError:
        return RATE_LIMIT_WAIT + 1
    return None


def fetch_repo(run_dir, source, fetcher, taken, sleep=time.sleep, now=time.time):
    """A github_repo source: the repository's metadata, the commit of the ref, the archive at that commit, and the
    root README . Returns (http-cache entries, run.json "repo", or None when refused)."""
    run, entries = pathlib.Path(run_dir), {}

    def get(url, **kw):
        for attempt in (1, 2):
            got = fetcher.get(url, **kw)
            entries[url] = cache_entry(url, got)
            wait = _rate_limit_wait(got, now())
            if wait is None:
                break
            if wait > RATE_LIMIT_WAIT or attempt == 2:
                raise Refused("github-rate-limited")
            sleep(max(wait, 0) + 1)
        if not isinstance(got["status"], int):
            raise Refused(got["status"][len("error:"):])
        return got

    def answered(got, missing):
        if got["status"] in missing:
            raise Refused(missing[got["status"]])
        if got["status"] != 200:
            raise Refused("repo-unavailable")
        return got["body"]

    try:
        owner, name, ref = parse_repo(source)
        body = answered(get(f"https://api.github.com/repos/{owner}/{name}"), {404: "repo-not-found"})
        try:
            info = JL.loads(body.decode("utf-8"))  # UTF-8 only: the harness and the gates read it so (review 7)
        except ValueError:
            raise Refused("bad-response") from None
        full = info.get("full_name") if isinstance(info, dict) else None
        m = REPO_FORM.fullmatch(full) if isinstance(full, str) else None
        if not m or m["ref"] is not None or m["repo"] in (".", ".."):
            raise Refused("bad-response")
        CT.write_bytes(run / "sources" / "github-repo.json", body)  # a reserved name: fetch_sources never gives it to a page
        ref = ref or info.get("default_branch")
        if not isinstance(ref, str) or not _ref_ok(ref):
            raise Refused("bad-response")
        body = answered(get(f"https://api.github.com/repos/{full}/commits/{ref}", accept="application/vnd.github.sha"),
                        {404: "ref-not-found", 422: "ref-not-found"})
        commit = body.decode("ascii", "replace")
        if not COMMIT_FORM.fullmatch(commit):
            raise Refused("bad-response")
        body = answered(get(f"https://codeload.github.com/{full}/tar.gz/{commit}", max_bytes=REPO_MAX_COMPRESSED), {})
        tree = extract_tarball(body, run / "repo")
    except Refused as refused:
        entries[f"github:{source}"] = {"status": f"error:{refused.code}"}
        return entries, None
    readmes = sorted((p for p in (run / "repo").iterdir()
                      if README.fullmatch(p.name) and p.is_file() and not p.is_symlink()),
                     key=lambda p: (p.name != "README.md", p.name))
    if readmes:
        stem, suffix = os.path.splitext(readmes[0].name)
        copy, n = f"{m['repo']}-{stem}{suffix}", 1
        while copy in taken:
            n += 1
            copy = f"{m['repo']}-{stem}-{n}{suffix}"
        taken.add(copy)
        CT.write_bytes(run / "sources" / copy, readmes[0].read_bytes())
    return entries, {"source": source, "full_name": full, "commit": commit, "files": tree["files"], "bytes": tree["bytes"],
                     "skipped": tree["skipped"][:SKIPPED_LISTED], "skipped_count": len(tree["skipped"])}


def source_key(source):
    """The http-cache.json key of a url or file source: the URL, or file:// and the absolute path; None for any other."""
    if not isinstance(source, dict):
        return None
    if isinstance(source.get("url"), str):
        return source["url"]
    if "url" not in source and isinstance(source.get("file"), str):
        return "file://" + urllib.parse.quote(source["file"], safe="/")  # no space or "|" in it: claims.md is a table
    return None


def read_file(path):
    """(bytes, None), or (None, the error code): a regular file at an absolute path, at most FILE_MAX_BYTES, UTF-8 text
    with no NUL byte."""
    if not os.path.isabs(path):
        return None, "bad-source"
    try:
        if not os.path.isfile(path):
            return None, "file-not-found"
        with open(path, "rb") as f:
            data = f.read(FILE_MAX_BYTES + 1)
    except OSError:
        return None, "file-not-found"
    if len(data) > FILE_MAX_BYTES:
        return None, "file-too-large"
    try:
        data.decode("utf-8")
    except UnicodeDecodeError:
        return None, "not-text"
    return (None, "not-text") if b"\x00" in data else (data, None)


def _is_repo(text):
    try:
        parse_repo(text)
        return True
    except Refused:
        return False


def all_refused(cache):
    """True when no source got an answer: every status is a refusal (a 404 is an answer)."""
    return bool(cache) and all(not isinstance(entry.get("status"), int) for entry in cache.values())


def _utf8(source):
    """False for a source holding text UTF-8 can't encode (a lone surrogate from a JSON escape): its host would go into
    run.json, which is UTF-8 (review 13 round 2)."""
    try:
        json.dumps(source, ensure_ascii=False).encode("utf-8")
    except ValueError:
        return False
    return True


def fetch_sources(run_dir, sources, fetcher):
    """Fetch every source not already in http-cache.json and write the stage's files, also when something breaks.
    Returns the cache entries."""
    run = pathlib.Path(run_dir)
    (run / "sources").mkdir(parents=True, exist_ok=True)
    (run / "http-bodies").mkdir(exist_ok=True)
    cache_path, meta_path = run / "http-cache.json", run / "run.json"
    cache = JL.loads(cache_path.read_text(encoding="utf-8")) if cache_path.is_file() else {}
    meta = JL.loads(meta_path.read_text(encoding="utf-8")) if meta_path.is_file() else {}
    # when the fetch began, in UTC, set once (null or "" count as unset); merge dates the report with it
    if not meta.get("fetched_at"):
        # time.time, not gmtime's own read: that one comes from a coarser clock and can be a second behind
        meta["fetched_at"] = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime(time.time()))
    taken = {p.name for p in (run / "sources").iterdir()} | {"github-repo.json"}  # the repository's, never a page's
    hosts = set()
    # one repository per run (the harness reads one repo/): the first well-formed github_repo source
    the_repo = next((s["github_repo"] for s in sources if isinstance(s, dict) and "url" not in s and "github_repo" in s
                     and _is_repo(s["github_repo"])), None)
    try:
        for source in sources:
            if (not isinstance(source, dict) or not all(isinstance(source[k], str) for k in SOURCE_KINDS if k in source)
                    or not _utf8(source)):
                cache.setdefault(json.dumps(source, sort_keys=True), {"status": "error:bad-source"})  # review 7 G3
                continue
            if "url" not in source:
                if "github_repo" in source:
                    spec, key = source["github_repo"], f"github:{source['github_repo']}"
                    if spec != the_repo:
                        cache.setdefault(key, {"status": "error:one-repo-per-run" if _is_repo(spec) else "error:bad-source"})
                        continue
                    hosts.update(("api.github.com", "codeload.github.com"))
                    stored = (meta.get("repo") or {}).get("source") == spec and (run / "repo").is_dir()
                    if key in cache or stored:
                        continue  # a stored response is never fetched again
                    entries, repo = fetch_repo(run, spec, fetcher, taken)
                    cache.update(entries)
                    if repo:
                        meta["repo"], meta["repo_commit"] = repo, repo["commit"]
                elif "file" in source:
                    key = source_key(source)
                    hosts.add(FILE_HOST)
                    if key in cache:
                        continue  # a stored response is never read again
                    CT.check_source_file(source["file"])  # onedroid audit: only the file its sources file lists
                    data, error = read_file(source["file"])
                    if error:
                        cache[key] = {"status": f"error:{error}"}
                        continue
                    base = os.path.basename(source["file"])
                    ext = FILE_EXTENSIONS.get(os.path.splitext(base)[1].lower(), "txt")
                    name = snapshot_name(FILE_HOST, base, ext, taken)
                    CT.write_bytes(run / "sources" / name, data)
                    digest = hashlib.sha256(data).hexdigest()
                    CT.write_bytes(run / "http-bodies" / digest, data)
                    cache[key] = {"status": 200, "sha256": digest, "bytes": len(data)}
                elif "social_profile" in source:
                    cache.setdefault(f"social:{source['social_profile']}", {"status": "error:platform-not-supported"})
                else:
                    cache.setdefault(json.dumps(source, sort_keys=True), {"status": "error:bad-source"})
                continue
            url = source["url"]
            try:
                host = urllib.parse.urlsplit(url).hostname
            except ValueError:
                host = None
            if host:
                hosts.add(host)
            if url in cache:
                continue  # a stored response is never fetched again
            got = fetcher.get(url)
            entry = cache_entry(url, got)
            if got["status"] == 200 and (not TEXT.match(got["content_type"] or "")
                                         or SCRIPT.match(got["content_type"] or "")):
                entry["status"] = "error:not-text"
            elif got["status"] == 200:
                parts = urllib.parse.urlsplit(url)
                name = snapshot_name(parts.hostname, parts.path, extension(got["content_type"]), taken)
                CT.write_bytes(run / "sources" / name, got["body"])
            cache[url] = entry
    finally:
        for body in fetcher.bodies:
            path = run / "http-bodies" / hashlib.sha256(body).hexdigest()
            if not path.exists():
                CT.write_bytes(path, body)
        fetcher.bodies.clear()
        CT.write_text(cache_path, json.dumps(cache, indent=1, sort_keys=True) + "\n", "utf-8")
        lines = [f"{hashlib.sha256(p.read_bytes()).hexdigest()}  sources/{p.name}"
                 for p in (run / "sources").iterdir() if p.is_file()]
        CT.write_text(run / "sources.sha256", "".join(l + "\n" for l in sorted(lines, key=lambda l: l.split("  ", 1)[1])),
                      "utf-8")
        CT.append_text(run / "fetch-log.jsonl", "".join(json.dumps({"run_id": meta.get("run_id"), **row}, sort_keys=True) + "\n"
                                                         for row in fetcher.log), "utf-8")
        fetcher.log.clear()
        meta["hosts"] = sorted(set(meta.get("hosts", [])) | hosts)
        # encoded first, then written whole to a temporary file that replaces run.json: a value UTF-8 can't hold, or a
        # write that fails part-way (a full disk), leaves run.json as it was (review 13 rounds 2 and 3)
        data = (json.dumps(meta, indent=1, ensure_ascii=False) + "\n").encode("utf-8")
        tmp = run / f".run.json.{os.getpid()}.tmp"
        try:
            if os.path.lexists(tmp):
                os.unlink(tmp)  # a name planted at the temporary file's place, a link included, is removed, never written
            with open(tmp, "xb") as out:  # created new: never through a link
                out.write(data)
            os.replace(tmp, meta_path)
        except BaseException:
            if tmp.exists():
                tmp.unlink()
            raise
    return cache


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("run_dir")
    ap.add_argument("sources", help="a JSON file: the request's source list")
    ap.add_argument("--extra-blocked", action="append", default=[], metavar="CIDR",
                    help="also refuse these ranges (the cluster's pod and service CIDRs)")
    a = ap.parse_args(argv)
    sources = JL.loads(pathlib.Path(a.sources).read_text(encoding="utf-8"))
    cache = fetch_sources(a.run_dir, sources, Fetcher(extra_blocked=a.extra_blocked))
    counts = {"fetched": sum(isinstance(v.get("status"), int) for v in cache.values()),
              "refused": sum(not isinstance(v.get("status"), int) for v in cache.values())}
    if all_refused(cache):
        print(json.dumps({"error": "NO_SOURCES", **counts}))
        return 1
    print(json.dumps(counts))
    return 0


if __name__ == "__main__":
    sys.exit(main())
