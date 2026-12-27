"""Focused static and fixture-log checks for scripts/blood-package-check."""
import importlib.machinery
import importlib.util
import json
from pathlib import Path
from types import SimpleNamespace

ROOT = Path(__file__).resolve().parents[2]
SCRIPT = ROOT / "scripts/blood-package-check"
loader = importlib.machinery.SourceFileLoader("blood_package_check", str(SCRIPT))
spec = importlib.util.spec_from_loader(loader.name, loader)
runtime = importlib.util.module_from_spec(spec)
loader.exec_module(runtime)
IMAGE, FIXTURE, WEB = "sha256:" + "a" * 64, "sha256:" + "b" * 64, "sha256:" + "c" * 64
CONTAINER = "d" * 64


def fails(function, *args):
    try:
        function(*args)
    except runtime.Failure:
        return
    raise AssertionError(f"{function.__name__} accepted invalid input")


def test_cli_metadata_commands():
    args = runtime.arguments(["--platform", "linux/arm64", "--backend-only"])
    assert args.platform == "linux/arm64" and args.backend_only
    assert runtime.resolve_platform(None, env={}, machine="x86_64") == "linux/amd64"
    assert runtime.resolve_platform("linux/arm64", env={"BLOOD_PLATFORM": "bad"}, machine="x86_64") == "linux/arm64"
    fails(runtime.resolve_platform, None, {"BLOOD_PLATFORM": "linux/386"}, "x86_64")
    line = f'{IMAGE} linux/arm64 ["/usr/local/bin/hearthd"] hearthd'
    runtime.check_image_metadata("runtime", IMAGE, "linux/arm64", line)
    fails(runtime.check_image_metadata, "runtime", IMAGE, "linux/amd64", line)
    fails(runtime.check_image_metadata, "runtime", IMAGE, "linux/arm64", line.replace("hearthd", "root"))
    command = runtime.build_command("runtime", "linux/arm64", Path("/tmp/r.iid"))
    assert "--load" in command and "--target" in command and "blood/Dockerfile" in command
    assert not any(flag in command for flag in ("--tag", "-t", "--push"))
    web = runtime.build_command("web", "linux/arm64", Path("/tmp/w.iid"))
    assert "web/Dockerfile" in web and "--target" not in web and web[-1] == "."
    daemon = runtime.daemon_command(IMAGE, "linux/arm64", Path("/tmp/d.cid"))
    assert daemon[daemon.index("--network") + 1] == "none" and "--read-only" in daemon
    assert daemon[daemon.index("--tmpfs") + 1] == runtime.TMPFS and not any(
        arg in daemon for arg in ("-p", "--publish", "--privileged"))
    http = runtime.fixture_command(FIXTURE, "linux/amd64", CONTAINER, Path("/tmp/h.cid"), Path("/repo/tests"))
    assert http[http.index("--network") + 1] == "container:" + CONTAINER
    assert http.index("-v") < http.index(FIXTURE) and http[http.index("-v") + 1] == "/repo/tests:/tests:ro"
    assert http[-2:] == ["/tests/packaged_http.py", "127.0.0.1:8080"]
    assert runtime.browser_command(IMAGE, WEB, "linux/arm64") == [
        "python3", "-B", "blood/tests/browser.py", "--image", IMAGE, "--web-image", WEB, "--platform", "linux/arm64"]


def test_probes_and_checks():
    # The real package gate exercises the network, linkage and rootfs probes.
    # Here malformed observations must fail even when there is a healthy peer.
    good = "UID PID PPID C STIME TTY TIME CMD\n65532 42 1 0 00:00 ? 00:00 /usr/local/bin/hearthd --create\n"
    runtime.check_top(good)
    fails(runtime.check_top, good + "65532 43 42 0 00:00 ? 00:00 hearthd\n")
    fails(runtime.check_top, "UID PID PPID C STIME TTY TIME CMD\n0 42 1 0 00:00 ? 00:00 hearthd\n")
    runtime.check_command("/usr/local/bin/hearthd", json.dumps(runtime.EXPECTED_ARGS))
    fails(runtime.check_command, "/bin/sh", json.dumps(runtime.EXPECTED_ARGS))
    fails(runtime.check_command, "/usr/local/bin/hearthd", json.dumps(["--create"]))
    status = "Name:\thearthd\nUid:\t65532\t65532\t65532\t65532\nGid:\t65532\t65532\t65532\t65532\n"
    runtime.check_pid1(status)
    fails(runtime.check_pid1, status.replace("65532", "0", 1))
    runtime.check_data_stats("65532 65532 700 directory", "65532 65532 600 regular file 4096")
    fails(runtime.check_data_stats, "65532 65532 755 directory", "65532 65532 600 regular file 4096")
    fails(runtime.check_data_stats, "65532 65532 700 directory", "65532 65532 644 regular file 4096")
    tmpfs = json.dumps({"/data": runtime.TMPFS.split(":", 1)[1]})
    runtime.check_daemon_inspect("true", "none", "false", tmpfs, "")
    fails(runtime.check_daemon_inspect, "true", "host", "false", tmpfs, "")
    assert runtime.safe_error("Traceback\nAssertionError: GET /healthz 500\n") == "AssertionError: GET /healthz 500"
    assert "{" not in runtime.safe_error('body {"secret":"x"}', "hidden")


def test_verdicts_and_cleanup():
    runtime.check_http(runtime.HTTP_VERDICT + "\n")
    fails(runtime.check_http, "Packaged HTTP, dashboard, OpenAPI, MCP, body limits and live SSE passed\n")
    runtime.check_browser("PASS browser\n")
    fails(runtime.check_browser, "PASS browser dashboard journey\n")
    events = [*runtime.DEFAULT_EVENTS]
    for case in runtime.EXTENDED_CASES:
        events += ["Running " + case, *runtime.CASE_EVENTS[case]]
    text = "\n".join(events + ["PASS"]) + "\n"
    runtime.verify_journey_output(text, "extended")
    fails(runtime.verify_journey_output, text.replace("KILL\n", ""), "extended")
    fails(runtime.verify_journey_output, text.replace("PASS\n", ""), "extended")
    fails(runtime.verify_journey_output, text + "Cleanup failed: docker rm\n", "extended")
    esphome = "\n".join(["Running esphome", *runtime.CASE_EVENTS["esphome"], "PASS"]) + "\n"
    runtime.verify_journey_output(esphome, "esphome")
    fails(runtime.verify_journey_output, "Running esphome\nSTART create\nSTOP\nPASS\n", "esphome")
    fails(runtime.verify_journey_output, "Running zwave\nSTART create\nSTOP\nPASS\n", "zwave")
    runtime.verify_journey_output(
        "Running zwave\nSTART create\nSTOP\nSTART existing\nSTOP\nPASS\n", "zwave")
    old_docker, old_run = runtime.docker, runtime.subprocess.run
    try:
        calls = []
        runtime.docker = lambda *a, **k: calls.append(a) or ""
        assert runtime.cleanup_owned([CONTAINER]) == [] and calls == [("rm", "-f", CONTAINER)]
        runtime.docker = lambda *a, **k: (_ for _ in ()).throw(runtime.Failure("down"))
        assert runtime.cleanup_owned([CONTAINER])
        runtime.subprocess.run = lambda *a, **k: SimpleNamespace(
            returncode=1, stdout='AssertionError: bad\n{"secret":"body"}\n')
        try:
            runtime.smoke(["x"], 5, "smoke")
        except runtime.Failure as error:
            assert "AssertionError: bad" in str(error) and "secret" not in str(error)
        else:
            raise AssertionError("failing smoke swallowed")
    finally:
        runtime.docker, runtime.subprocess.run = old_docker, old_run


if __name__ == "__main__":
    test_cli_metadata_commands()
    test_probes_and_checks()
    test_verdicts_and_cleanup()
    print("PASS package_runtime (3 checks)")
