"""Behavior checks for browser.py using local stubs only (no Docker or sockets)."""

from contextlib import contextmanager, redirect_stdout
import io
from pathlib import Path
import signal
import subprocess
import sys
import tempfile
import threading
import time
from types import SimpleNamespace

sys.path.insert(0, str(Path(__file__).resolve().parent))
import browser


IMAGE = "sha256:" + "a" * 64
WEB_IMAGE = "sha256:" + "b" * 64
PLATFORM = "linux/arm64"
WEB_ID = "c" * 64
DAEMON_ID = "d" * 64
PORT = 4242
TOKEN = "synthetic-lifecycle-key"
PROXY_FLAGS = tuple(item for proxy in
                    ("http_proxy", "https_proxy", "all_proxy", "ftp_proxy", "no_proxy")
                    for item in ("-e", proxy + "=", "-e", proxy.upper() + "="))


@contextmanager
def stubbed_runtime(docker_impl, events):
    names = ("docker", "Relay", "wait_ready", "seed", "check_proxy", "browser")
    saved = {name: getattr(browser, name) for name in names}
    saved_document = browser.lifecycle.document

    class FakeRelay:
        def __init__(self, container):
            self.container = container
            self.port = PORT
            events.append(("relay-open", container))

        def close(self):
            events.append(("relay-close", self.container))

    try:
        browser.docker = docker_impl
        browser.Relay = FakeRelay
        browser.wait_ready = lambda port, deadline: events.append(("ready", port))
        browser.seed = lambda port, deadline: (
            events.append(("seed", port)) or ("dash-1", "ent-1"))
        browser.check_proxy = lambda port, deadline: events.append(("proxy", port))
        browser.browser = lambda web, port, dashboard, entity: events.append(
            ("browser", str(web), port, dashboard, entity))

        def document(port, path, deadline):
            events.append(("document", port, path))
            return {"status": "ready"}

        browser.lifecycle.document = document
        yield
    finally:
        for name, value in saved.items():
            setattr(browser, name, value)
        browser.lifecycle.document = saved_document


def make_docker(events, calls, *, fail_rm=None):
    def fake(*args, **kwargs):
        calls.append((args, kwargs))
        events.append(("docker", args))
        if args[0] == "image":
            return f"{args[-1]} {PLATFORM}"
        if args[:2] == ("run", "-d"):
            name = args[args.index("--name") + 1]
            if name.endswith("-web"):
                return WEB_ID
            if name.endswith("-daemon"):
                return DAEMON_ID
            raise AssertionError(f"unexpected container name {name}")
        if args[0] == "top":
            return (
                "UID PID PPID C STIME TTY TIME CMD\n"
                "65532 7 0 0 00:00 ? 00:00 /usr/local/bin/hearthd\n"
            )
        if args[0] == "inspect":
            return "65532:65532"
        if args[0] == "kill":
            return ""
        if args[0] == "wait":
            return "0"
        if args[0] == "rm":
            if fail_rm is not None and fail_rm(args[2]):
                raise browser.DockerError("rm failed")
            return ""
        raise AssertionError(f"unexpected docker command {args}")
    return fake


def test_config():
    assert browser.config_text() == (
        "http_addr: 127.0.0.1:8080\n"
        "sqlite_path: /data/hearthd.db\n"
        "household_timezone: UTC\n"
        "agent:\n"
        "  base_url: https://127.0.0.1:1\n"
        "  starter_questions: {enabled: false}\n"
        "adapters:\n"
        "  - kind: simulator\n"
        "    adapter_id: sim\n"
        "    settings: {}\n"
    )


def test_public_docker_command_path():
    events, calls = [], []
    docker = make_docker(events, calls)
    web_root = Path(browser.__file__).resolve().parents[2]
    args = SimpleNamespace(image=IMAGE, web_image=WEB_IMAGE, platform=PLATFORM, web=web_root)
    config = Path("/tmp/hearth-browser-case/hearthd.yaml")
    with stubbed_runtime(docker, events):
        browser.run(args, config)

    images = [entry for entry, _ in calls if entry[0] == "image"]
    assert images == [
        ("image", "inspect", "--format", "{{.Id}} {{.Os}}/{{.Architecture}}", IMAGE),
        ("image", "inspect", "--format", "{{.Id}} {{.Os}}/{{.Architecture}}", WEB_IMAGE),
    ]
    runs = [entry for entry, _ in calls if entry[:2] == ("run", "-d")]
    assert len(runs) == 2
    web_cmd, daemon_cmd = runs
    web_name = web_cmd[web_cmd.index("--name") + 1]
    daemon_name = daemon_cmd[daemon_cmd.index("--name") + 1]
    assert web_cmd == (
        "run", "-d", "--pull=never", "--platform", PLATFORM,
        "--name", web_name, "--network", "none",
        "-e", "HEARTHD_URL=http://127.0.0.1:8080",
        *PROXY_FLAGS, WEB_IMAGE,
    )
    assert daemon_cmd == (
        "run", "-d", "--pull=never", "--platform", PLATFORM,
        "--name", daemon_name, "--user", "65532:65532",
        "--network", f"container:{WEB_ID}",
        "--tmpfs", "/data:rw,noexec,nosuid,nodev,size=64m,uid=65532,gid=65532,mode=0700",
        "-v", f"{config.parent}:/config:ro",
        "-e", f"HEARTH_OPENAI_API_KEY={TOKEN}",
        *PROXY_FLAGS, IMAGE, "--config", "/config/hearthd.yaml", "--create",
    )
    assert [entry for entry, _ in calls if entry[0] == "top"] == [("top", DAEMON_ID)]
    assert [entry for entry, _ in calls if entry[0] == "inspect"] == [
        ("inspect", "--format", "{{.Config.User}}", DAEMON_ID)]
    assert [entry for entry, _ in calls if entry[0] == "kill"] == [
        ("kill", "--signal", "TERM", DAEMON_ID)]
    assert [entry for entry, _ in calls if entry[0] == "wait"] == [("wait", DAEMON_ID)]
    assert [entry for entry, _ in calls if entry[0] == "rm"] == [
        ("rm", "-f", DAEMON_ID), ("rm", "-f", WEB_ID)]
    assert events == [
        ("docker", images[0]),
        ("docker", images[1]),
        ("docker", web_cmd),
        ("docker", daemon_cmd),
        ("relay-open", WEB_ID),
        ("ready", PORT),
        ("docker", ("top", DAEMON_ID)),
        ("docker", ("inspect", "--format", "{{.Config.User}}", DAEMON_ID)),
        ("seed", PORT),
        ("proxy", PORT),
        ("browser", str(web_root.resolve()), PORT, "dash-1", "ent-1"),
        ("document", PORT, "/readyz"),
        ("docker", ("kill", "--signal", "TERM", DAEMON_ID)),
        ("docker", ("wait", DAEMON_ID)),
        ("relay-close", WEB_ID),
        ("docker", ("rm", "-f", DAEMON_ID)),
        ("docker", ("rm", "-f", WEB_ID)),
    ]


def test_main_success_prints_single_pass_line():
    events, calls = [], []
    docker = make_docker(events, calls)
    with tempfile.TemporaryDirectory(prefix="pkg-browser-") as directory:
        web = Path(directory)
        script = web / "scripts" / "browser-dashboard-e2e.ts"
        script.parent.mkdir()
        script.write_text("// stub\n")
        args = SimpleNamespace(image=IMAGE, web_image=WEB_IMAGE, platform=PLATFORM, web=web)
        output = io.StringIO()
        with stubbed_runtime(docker, events):
            with redirect_stdout(output):
                browser.main(args)
    assert output.getvalue() == "PASS browser\n"


def test_cleanup_failure_blocks_pass_and_removes_both():
    events, calls = [], []
    docker = make_docker(events, calls, fail_rm=lambda container: container == DAEMON_ID)
    with tempfile.TemporaryDirectory(prefix="pkg-browser-") as directory:
        web = Path(directory)
        script = web / "scripts" / "browser-dashboard-e2e.ts"
        script.parent.mkdir()
        script.write_text("// stub\n")
        args = SimpleNamespace(image=IMAGE, web_image=WEB_IMAGE, platform=PLATFORM, web=web)
        output = io.StringIO()
        with stubbed_runtime(docker, events):
            try:
                with redirect_stdout(output):
                    browser.main(args)
            except browser.DockerError:
                pass
            else:
                raise AssertionError("cleanup failure printed success")
    assert output.getvalue() == ""
    assert [entry for entry, _ in calls if entry[0] == "rm"] == [
        ("rm", "-f", DAEMON_ID), ("rm", "-f", WEB_ID)]


def test_stop_daemon_bounded_fallback():
    calls = []
    old_docker = browser.docker
    try:
        def stuck(*args, **kwargs):
            calls.append((args, kwargs.get("timeout")))
            if args[0] == "wait":
                if sum(1 for entry, _ in calls if entry[0] == "wait") == 1:
                    raise browser.DockerError("wait timed out")
                return "137"
            return ""
        browser.docker = stuck
        assert browser.stop_daemon(DAEMON_ID, 7) == 137
    finally:
        browser.docker = old_docker
    assert [entry for entry, _ in calls] == [
        ("kill", "--signal", "TERM", DAEMON_ID), ("wait", DAEMON_ID),
        ("kill", "--signal", "KILL", DAEMON_ID), ("wait", DAEMON_ID),
    ]
    assert all(timeout == 7 for _, timeout in calls)


def test_relay_reap_and_close_children():
    class FakeProc:
        def __init__(self):
            self.events = []
            self.alive = True

        def poll(self):
            return None if self.alive else 0

        def terminate(self):
            self.events.append("terminate")

        def kill(self):
            self.events.append("kill")
            self.alive = False

        def wait(self, timeout=None):
            self.events.append(("wait", timeout))
            if "kill" in self.events:
                self.alive = False
                return 0
            raise subprocess.TimeoutExpired("relay", timeout)

    proc = FakeProc()
    browser.Relay._reap(proc)
    assert proc.events == ["terminate", ("wait", 1), "kill", ("wait", 1)]

    events = []
    class Stream:
        def close(self):
            events.append("stdin-close")
    class Child(FakeProc):
        def __init__(self):
            super().__init__()
            self.stdin = Stream()
        def terminate(self):
            events.append("terminate")
        def kill(self):
            events.append("kill")
            self.alive = False
        def wait(self, timeout=None):
            events.append(("wait", timeout))
            self.alive = False
            return 0
    class Listener:
        def close(self):
            events.append("listener-close")
    class Client:
        def shutdown(self, how):
            events.append("client-shutdown")
        def close(self):
            events.append("client-close")
    class Thread:
        def __init__(self, name):
            self.name = name
        def join(self, timeout=None):
            events.append(("join", self.name))

    child = Child()
    relay = object.__new__(browser.Relay)
    relay.lock = threading.Lock()
    relay.closed = False
    relay.container = WEB_ID
    relay.listener = Listener()
    relay.acceptor = Thread("accept")
    relay.clients = {Client()}
    relay.children = {child}
    relay.threads = {Thread("handler")}
    relay.close()
    assert "listener-close" in events and "client-close" in events
    assert "stdin-close" in events and "terminate" in events
    assert "kill" in events and ("wait", 1) in events
    assert not child.alive
    assert ("join", "accept") in events and ("join", "handler") in events


def test_browser_group_timeout_killed_and_reaped():
    class Child:
        pid = 4321
        def __init__(self):
            self.waits = []
            self.alive = True
        def wait(self, timeout=None):
            self.waits.append(timeout)
            if len(self.waits) == 1:
                raise subprocess.TimeoutExpired("node", timeout)
            self.alive = False
            return -signal.SIGKILL
        def poll(self):
            return None if self.alive else -signal.SIGKILL

    child = Child()
    killed = []
    old_popen, old_killpg = browser.subprocess.Popen, browser.os.killpg
    try:
        browser.subprocess.Popen = lambda *args, **kwargs: child
        browser.os.killpg = lambda pid, sig: killed.append((pid, sig))
        try:
            browser.browser(Path("/web"), PORT, "dash-1", "ent-1")
        except AssertionError as error:
            assert "90s" in str(error)
        else:
            raise AssertionError("browser timeout was not reported")
    finally:
        browser.subprocess.Popen, browser.os.killpg = old_popen, old_killpg
    assert killed == [(4321, signal.SIGKILL)]
    assert child.waits == [90, 5]
    assert not child.alive


def test_mcp_stream_headers_and_frames():
    headers = {"Content-Type": "text/event-stream",
               "Cache-Control": "no-cache, no-transform"}
    reply = (
        b'event: message\n'
        b'data: {"jsonrpc":"2.0","id":1,"result":{"tools":[{"name":"ping"}]}}\n\n'
    )
    seen = {}
    old_fetch = browser.fetch
    try:
        def fake_fetch(port, method, path, deadline, headers=None, body=None, limit=None):
            seen.update(method=method, path=path, headers=headers, body=body)
            return 200, reply_headers, reply
        reply_headers = headers
        browser.fetch = fake_fetch
        browser.check_mcp(PORT, time.monotonic() + 1)
    finally:
        browser.fetch = old_fetch
    assert seen["method"] == "POST" and seen["path"] == "/mcp"
    assert seen["headers"]["Accept"] == "application/json, text/event-stream"


def test_proxy_expected_urls_and_no_lease():
    html = b'<!doctype html><script type="module" src="/assets/app-123.js"></script>'
    javascript = b'console.log("ok")'
    spec = b'{"openapi":"3.1.0","paths":{"/v1/household":{}}}'
    schema = b'{"type":"object","properties":{"runtime":{"type":"object"}}}'
    docs = b'<html><elements-api apiDescriptionUrl="/openapi.yaml"></elements-api></html>'
    adapter = b'{"id":"sim","health":{"runtime":{"status":"online"}}}'
    responses = {
        ("GET", "/"): (200, {"Content-Type": "text/html"}, html),
        ("GET", "/assets/app-123.js"): (
            200, {"Content-Type": "application/javascript"}, javascript),
        ("GET", "/dashboards/office"): (200, {"Content-Type": "text/html"}, html),
        ("GET", "/mcp.json"): (404, {"Content-Type": "text/plain"}, b"Not Found\n"),
        ("GET", "/openapi.json"): (
            200, {"Content-Type": "application/openapi+json"}, spec),
        ("GET", "/openapi.yaml"): (
            200, {"Content-Type": "application/openapi+yaml"}, spec),
        ("GET", "/schemas/AdapterRuntimeEvidenceBody.json"): (
            200, {"Content-Type": "application/json"}, schema),
        ("GET", "/docs"): (200, {"Content-Type": "text/html"}, docs),
        ("GET", "/v1/adapters/sim"): (
            200, {"Content-Type": "application/json"}, adapter),
    }
    seen_paths, missing, called = [], [], []
    old_fetch = browser.fetch
    old_missing = browser.lifecycle.missing_route
    old_mcp, old_facts = browser.check_mcp, browser.check_facts

    def run(adapter_body):
        local_responses = dict(responses)
        local_responses[("GET", "/v1/adapters/sim")] = (
            200, {"Content-Type": "application/json"}, adapter_body)
        seen_paths.clear()
        missing.clear()
        called.clear()

        def fake_fetch(port, method, path, deadline, headers=None, body=None, limit=None):
            seen_paths.append(path)
            try:
                return local_responses[(method, path)]
            except KeyError:
                raise AssertionError(f"unexpected fetch {method} {path}") from None

        browser.fetch = fake_fetch
        browser.lifecycle.missing_route = (
            lambda port, path, deadline: missing.append(path))
        browser.check_mcp = lambda port, deadline: called.append("mcp")
        browser.check_facts = lambda port, deadline: called.append("facts")
        browser.check_proxy(PORT, time.monotonic() + 1)

    try:
        run(adapter)
        assert missing == ["/v1/no-such-route", "/openapi/no-such-route"]
        assert called == ["mcp", "facts"]
        for path in ("/", "/assets/app-123.js", "/dashboards/office", "/mcp.json",
                     "/openapi.json", "/openapi.yaml",
                     "/schemas/AdapterRuntimeEvidenceBody.json", "/docs",
                     "/v1/adapters/sim"):
            assert path in seen_paths
        try:
            run(b'{"id":"sim","last_heartbeat_at":"2026-01-01T00:00:00Z"}')
        except AssertionError as error:
            assert "lease" in str(error)
        else:
            raise AssertionError("exposed lease field was accepted")
    finally:
        browser.fetch = old_fetch
        browser.lifecycle.missing_route = old_missing
        browser.check_mcp, browser.check_facts = old_mcp, old_facts


def main():
    tests = [value for name, value in sorted(globals().items())
             if name.startswith("test_") and callable(value)]
    for test in tests:
        test()
    print(f"PASS package_browser ({len(tests)} checks)")


if __name__ == "__main__":
    main()
