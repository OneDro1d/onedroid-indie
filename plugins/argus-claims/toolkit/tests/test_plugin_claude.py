# SPDX-License-Identifier: Apache-2.0
""" step 3: the plugin as the real `claude` binary sees it ( "Local Claude Code",,
, 's readings QA 17 and QA 18). Never a session and never a model call: only `claude --version`,
`claude plugin validate`, and `claude --plugin-dir <repository> plugin list` / `plugin details`.

The binary is the one in CLAUDE_CODE_EXECPATH when that is set to an executable file, otherwise `claude` on PATH; each
test is skipped, with the reason printed, only when neither answers v2.1.289 or newer (QA 18). Every command runs with a
throwaway HOME, CLAUDE_CONFIG_DIR and XDG folders, with no ANTHROPIC_* or CLAUDE* variable, and inside `unshare -rn`
(no network) where that works, so the user's own Claude Code configuration is never read or changed."""
import json
import os
import pathlib
import re
import shutil
import subprocess
import tempfile
import unittest

TOOLKIT = pathlib.Path(__file__).resolve().parent.parent
REPO = TOOLKIT.parent
MIN = (2, 1, 289)  # validate checks a marketplace and its plugin together from v2.1.289
TIMEOUT = 300
VERSION = re.compile(r"([0-9]+)\.([0-9]+)\.([0-9]+)(?![0-9])")
STATE = {}


def isolated(tmp):
    """The environment every command gets: a throwaway home and config, and no Anthropic or Claude variable."""
    home = pathlib.Path(tmp) / "home"
    for sub in ("", ".config", ".cache", ".local/share", ".local/state"):
        (home / sub).mkdir(parents=True, exist_ok=True)
    (pathlib.Path(tmp) / "config").mkdir(exist_ok=True)
    env = {k: v for k, v in os.environ.items() if not k.startswith(("ANTHROPIC", "CLAUDE")) and k not in ("HOME",)
           and not k.startswith("XDG_")}
    env.update(HOME=str(home), CLAUDE_CONFIG_DIR=str(pathlib.Path(tmp) / "config"),
               XDG_CONFIG_HOME=str(home / ".config"), XDG_CACHE_HOME=str(home / ".cache"),
               XDG_DATA_HOME=str(home / ".local/share"), XDG_STATE_HOME=str(home / ".local/state"),
               DISABLE_AUTOUPDATER="1")
    return env


def no_network():
    """["unshare", "-rn"] when an unprivileged network namespace works here, else []."""
    unshare = shutil.which("unshare")
    if unshare is None:
        return []
    try:
        done = subprocess.run([unshare, "-rn", "true"], capture_output=True, timeout=30)
    except (OSError, subprocess.SubprocessError):
        return []
    return [unshare, "-rn"] if done.returncode == 0 else []


def run(binary, *args, tmp, cwd=None):
    return subprocess.run(STATE["prefix"] + [binary, *map(str, args)], capture_output=True, text=True,
                          stdin=subprocess.DEVNULL, timeout=TIMEOUT, env=isolated(tmp), cwd=cwd or tmp)


def version(binary, tmp):
    try:
        done = run(binary, "--version", tmp=tmp)
    except (OSError, subprocess.SubprocessError):
        return None
    m = VERSION.search(done.stdout) if done.returncode == 0 else None
    return tuple(int(x) for x in m.groups()) if m else None


def candidates():
    """QA 18: CLAUDE_CODE_EXECPATH when set to an executable file, then `claude` on PATH."""
    out = []
    execpath = os.environ.get("CLAUDE_CODE_EXECPATH", "")
    if os.path.isabs(execpath) and os.path.isfile(execpath) and os.access(execpath, os.X_OK):
        out.append(("CLAUDE_CODE_EXECPATH", execpath))
    found = shutil.which("claude")
    if found:
        out.append(("PATH", os.path.abspath(found)))
    return out


def user_config():
    """(path, mtime_ns, size) of the user's own Claude Code config files that exist: none of them may change."""
    paths = [pathlib.Path.home() / ".claude.json", pathlib.Path.home() / ".claude" / ".claude.json"]
    if os.environ.get("CLAUDE_CONFIG_DIR"):
        paths.append(pathlib.Path(os.environ["CLAUDE_CONFIG_DIR"]) / ".claude.json")
    return [(str(p), p.stat().st_mtime_ns, p.stat().st_size) for p in paths if p.is_file()]


def setUpModule():
    STATE["prefix"] = no_network()
    STATE["config"] = user_config()
    STATE["binary"], STATE["why"], asked = None, None, []
    with tempfile.TemporaryDirectory() as tmp:
        for source, binary in candidates():
            v = version(binary, tmp)
            asked.append(f"{source} {binary}: {'.'.join(map(str, v)) if v else 'no version'}")
            if v is not None and v >= MIN:
                STATE["binary"], STATE["version"], STATE["source"] = binary, v, source
                break
    if STATE["binary"] is None:
        STATE["why"] = ("no claude v%d.%d.%d or newer: " % MIN) + ("; ".join(asked) or "none found")
        print(f"\ntest_plugin_claude: skipped: {STATE['why']}")
    else:
        print(f"\ntest_plugin_claude: {STATE['source']} {STATE['binary']} "
              f"v{'.'.join(map(str, STATE['version']))}, network: {'unshare -rn' if STATE['prefix'] else 'not isolated'}")


class LocalClaude(unittest.TestCase):
    def setUp(self):
        if STATE["binary"] is None:
            self.skipTest(STATE["why"])
        self._tmp = tempfile.TemporaryDirectory()
        self.tmp = pathlib.Path(self._tmp.name)

    def tearDown(self):
        self._tmp.cleanup()

    def claude(self, *args):
        return run(STATE["binary"], *args, tmp=self.tmp)

    def test_3_38_validate_passes_with_only_the_missing_version(self):  # QA 17
        done = self.claude("plugin", "validate", REPO, "--json")
        self.assertEqual(done.returncode, 0, done.stdout + done.stderr)
        report = json.loads(done.stdout)
        self.assertIs(report["success"], True)
        self.assertEqual(report["manifest"]["type"], "plugin")  # the marketplace manifest is at the Indie repo root
        checked = [report["manifest"]] + list(report["contents"])
        self.assertIn("plugin", [c.get("type") for c in checked])
        for item in checked:
            with self.subTest(file=item.get("file")):
                self.assertEqual(item["errors"], [])
                for warning in item["warnings"]:  # QA 17: every warning left is the missing version
                    self.assertTrue(warning["message"].startswith("No version specified"), warning)

    def test_3_39_plugin_dir_lists_it_inline_for_the_session(self):
        done = self.claude("--plugin-dir", REPO, "plugin", "list", "--json")
        self.assertEqual(done.returncode, 0, done.stdout + done.stderr)
        listed = {p["id"]: p for p in json.loads(done.stdout)}
        self.assertIn("argus-claims@inline", listed)
        plugin = listed["argus-claims@inline"]
        self.assertEqual(plugin["scope"], "session")
        self.assertFalse(plugin.get("errors"), plugin)
        self.assertEqual(os.path.realpath(plugin.get("installPath", REPO)), os.path.realpath(REPO))  # in place

    def test_3_39_details_names_every_component(self):  # the four agents, run, both hook events, tools
        done = self.claude("--plugin-dir", REPO, "plugin", "details", "argus-claims")
        self.assertEqual(done.returncode, 0, done.stdout + done.stderr)
        text = done.stdout
        self.assertIn("Component inventory", text)
        for name in ("lister", "prover", "disprover", "holdout", "run", "SubagentStop", "PostToolUse", "tools"):
            with self.subTest(name=name):
                self.assertRegex(text, rf"(?<![A-Za-z]){re.escape(name)}(?![A-Za-z])")

    def test_zz_the_users_own_config_is_unchanged(self):  # the commands ran with a throwaway home
        self.assertEqual(user_config(), STATE["config"])


if __name__ == "__main__":
    unittest.main()
