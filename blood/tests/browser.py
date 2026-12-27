"""Exercise the packaged dashboard and hearthd containers through a loopback relay."""

import argparse
from contextlib import closing, suppress
import http.client
import json
import os
from pathlib import Path
import re
import signal
import socket
import subprocess
import tempfile
import threading
import time
import uuid

import lifecycle


SCRIPT = "scripts/browser-dashboard-e2e.ts"
START = 30
STOP = 10
BROWSER_TIMEOUT = 90
MAX_BODY = 8 * 1024 * 1024
CHUNK = 65536
DEEP_PATH = "/dashboards/office"
LEASE_FIELDS = (b"lease_expires_at", b"last_heartbeat_at")
MCP_PREFIX = b"event: message\ndata: "
PROXIES = ("http_proxy", "https_proxy", "all_proxy", "ftp_proxy", "no_proxy")


class DockerError(RuntimeError):
    pass


def docker(*args, timeout=30):
    command = ["docker", *args]
    try:
        result = subprocess.run(
            command, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
            stderr=subprocess.DEVNULL, timeout=timeout,
        )
    except (OSError, subprocess.TimeoutExpired) as error:
        raise DockerError(f"docker {args[0]} failed") from error
    if result.returncode:
        raise DockerError(f"docker {args[0]} exited with status {result.returncode}")
    if len(result.stdout) > 65536:
        raise DockerError("docker output exceeded bounds")
    try:
        return result.stdout.decode("utf-8").strip()
    except UnicodeError as error:
        raise DockerError("unexpected docker output") from error


def image_id(value):
    if not re.fullmatch(r"sha256:[0-9a-f]{64}", value):
        raise argparse.ArgumentTypeError("expected a full lowercase sha256 image ID")
    return value


def arguments():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--image", type=image_id, required=True)
    parser.add_argument("--web-image", type=image_id, required=True)
    parser.add_argument("--platform", choices=("linux/arm64", "linux/amd64"), required=True)
    parser.add_argument("--web", type=Path, default=Path(__file__).resolve().parents[2] / "web")
    return parser


def config_text(sqlite_path="/data/hearthd.db"):
    return (
        "http_addr: 127.0.0.1:8080\n"
        f"sqlite_path: {sqlite_path}\n"
        "household_timezone: UTC\n"
        "agent:\n"
        "  base_url: https://127.0.0.1:1\n"
        "  starter_questions: {enabled: false}\n"
        + lifecycle.SIMULATOR
    )


def proxy_env():
    return [item for proxy in PROXIES
            for item in ("-e", proxy + "=", "-e", proxy.upper() + "=")]


def web_options(web_image, platform, name):
    return [
        "--pull=never", "--platform", platform,
        "--name", name, "--network", "none",
        "-e", "HEARTHD_URL=http://127.0.0.1:8080",
        *proxy_env(), web_image,
    ]


def daemon_options(image, platform, name, web_id, config):
    return [
        "--pull=never", "--platform", platform,
        "--name", name, "--user", "65532:65532",
        "--network", f"container:{web_id}",
        "--tmpfs", "/data:rw,noexec,nosuid,nodev,size=64m,uid=65532,gid=65532,mode=0700",
        "-v", f"{config.parent}:/config:ro",
        "-e", f"HEARTH_OPENAI_API_KEY={lifecycle.KEY}",
        *proxy_env(), image, "--config", "/config/hearthd.yaml", "--create",
    ]


def relay_command(container):
    return ["docker", "exec", "-i", container,
            "/bin/busybox", "nc", "127.0.0.1", "80"]


class Relay:
    """Bridge accepted loopback sockets to nginx through docker exec."""

    def __init__(self, container):
        self.container = container
        self.lock = threading.Lock()
        self.closed = False
        self.clients = set()
        self.children = set()
        self.threads = set()
        self.listener = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
        self.listener.bind(("127.0.0.1", 0))
        self.listener.listen(64)
        self.listener.settimeout(0.5)
        self.port = self.listener.getsockname()[1]
        self.acceptor = threading.Thread(target=self._accept, daemon=True)
        self.acceptor.start()

    def _accept(self):
        while True:
            with self.lock:
                if self.closed:
                    return
            try:
                client, address = self.listener.accept()
            except socket.timeout:
                continue
            except OSError:
                return
            if address[0] != "127.0.0.1":
                client.close()
                continue
            with self.lock:
                if self.closed:
                    client.close()
                    return
                thread = threading.Thread(target=self._serve, args=(client,), daemon=True)
                self.clients.add(client)
                self.threads.add(thread)
            thread.start()

    def _serve(self, client):
        proc = sender = None
        try:
            proc = subprocess.Popen(
                relay_command(self.container), stdin=subprocess.PIPE,
                stdout=subprocess.PIPE, stderr=subprocess.DEVNULL,
                start_new_session=True,
            )
            with self.lock:
                if self.closed:
                    return
                self.children.add(proc)
            sender = threading.Thread(target=self._send, args=(client, proc), daemon=True)
            sender.start()
            self._receive(client, proc)
        except (OSError, ValueError):
            pass
        finally:
            with suppress(OSError):
                client.shutdown(socket.SHUT_RDWR)
            with suppress(OSError):
                client.close()
            if proc is not None:
                with suppress(OSError, ValueError):
                    proc.stdin.close()
            if sender is not None:
                sender.join(timeout=1)
            if proc is not None:
                with suppress(OSError, ValueError):
                    proc.stdout.close()
                self._reap(proc)
                with self.lock:
                    self.children.discard(proc)
            with self.lock:
                self.clients.discard(client)
                self.threads.discard(threading.current_thread())

    @staticmethod
    def _send(client, proc):
        try:
            while True:
                data = client.recv(CHUNK)
                if not data:
                    break
                proc.stdin.write(data)
                proc.stdin.flush()
        except (OSError, ValueError):
            pass
        finally:
            with suppress(OSError, ValueError):
                proc.stdin.close()

    @staticmethod
    def _receive(client, proc):
        try:
            while True:
                data = os.read(proc.stdout.fileno(), CHUNK)
                if not data:
                    return
                client.sendall(data)
        except (OSError, ValueError):
            pass

    @staticmethod
    def _reap(proc):
        if proc.poll() is None:
            with suppress(OSError):
                proc.terminate()
            try:
                proc.wait(timeout=1)
            except subprocess.TimeoutExpired:
                with suppress(OSError):
                    proc.kill()
                with suppress(subprocess.TimeoutExpired):
                    proc.wait(timeout=1)

    def close(self):
        with self.lock:
            if self.closed:
                return
            self.closed = True
            listener = self.listener
        with suppress(OSError):
            listener.close()
        self.acceptor.join(timeout=2)
        with self.lock:
            clients = list(self.clients)
            children = list(self.children)
            threads = list(self.threads)
        for client in clients:
            with suppress(OSError):
                client.shutdown(socket.SHUT_RDWR)
            with suppress(OSError):
                client.close()
        for proc in children:
            with suppress(OSError, ValueError):
                proc.stdin.close()
            if proc.poll() is None:
                with suppress(OSError):
                    proc.terminate()
        deadline = time.monotonic() + 5
        for thread in threads:
            thread.join(timeout=max(0, deadline - time.monotonic()))
        for proc in children:
            if proc.poll() is None:
                with suppress(OSError):
                    proc.kill()
                with suppress(subprocess.TimeoutExpired, OSError):
                    proc.wait(timeout=1)


def verify_image(image, platform):
    line = docker("image", "inspect", "--format",
                  "{{.Id}} {{.Os}}/{{.Architecture}}", image)
    fields = line.split()
    if len(fields) != 2 or fields[0] != image:
        raise AssertionError("image ID inspection did not match the supplied ID")
    if fields[1] != platform:
        raise AssertionError(f"image platform {fields[1]} does not match {platform}")


def verify_daemon(container):
    lines = [line for line in docker("top", container).splitlines() if line.strip()]
    if len(lines) != 2:
        raise AssertionError("expected exactly one daemon process")
    fields = lines[1].split()
    if (len(fields) < 2 or fields[0] in ("0", "root")
            or (fields[0].isdigit() and int(fields[0]) != 65532)
            or "hearthd" not in lines[1]):
        raise AssertionError("expected one nonroot hearthd process")
    if docker("inspect", "--format", "{{.Config.User}}", container) != "65532:65532":
        raise AssertionError("daemon container is not pinned nonroot")


def wait_ready(port, deadline):
    while True:
        try:
            status, _, body = fetch(port, "GET", "/readyz", deadline)
            if status == 200:
                try:
                    ready = json.loads(body) == {"status": "ready"}
                except ValueError:
                    ready = False
                if not ready:
                    raise AssertionError("unexpected readiness response")
                return
        except (OSError, http.client.HTTPException, TimeoutError):
            pass
        if time.monotonic() >= deadline:
            raise AssertionError("hearthd did not become ready before the deadline")
        time.sleep(min(0.1, max(0, deadline - time.monotonic())))


def fetch(port, method, path, deadline, headers=None, body=None, limit=MAX_BODY):
    timeout = lifecycle.remaining(deadline)
    with closing(http.client.HTTPConnection("127.0.0.1", port, timeout=timeout)) as conn:
        conn.request(method, path, body, headers or {})
        with conn.getresponse() as response:
            data = response.read(limit + 1)
            if len(data) > limit:
                raise AssertionError(f"{path}: response exceeded bounds")
            return response.status, response.headers, data


def decode(label, body):
    try:
        return json.loads(body)
    except ValueError as error:
        raise AssertionError(f"{label}: invalid JSON") from error


def no_lease(label, body):
    for field in LEASE_FIELDS:
        if field in body:
            raise AssertionError(f"{label}: exposed lease field")


def check_mcp(port, deadline):
    body = json.dumps({"jsonrpc": "2.0", "id": 1, "method": "tools/list"}).encode()
    status, headers, reply = fetch(
        port, "POST", "/mcp", deadline,
        {"Content-Type": "application/json", "Accept": "application/json, text/event-stream"},
        body,
    )
    if (status != 200 or headers.get("Content-Type") != "text/event-stream"
            or headers.get("Cache-Control") != "no-cache, no-transform"):
        raise AssertionError("MCP endpoint was not proxied as an event stream")
    frames = reply.split(b"\n\n")
    if frames[-1] != b"" or len(frames) < 2:
        raise AssertionError("MCP endpoint did not return complete SSE frames")
    tools = None
    for frame in frames[:-1]:
        if not frame.startswith(MCP_PREFIX) or b"\n" in frame[len(MCP_PREFIX):]:
            raise AssertionError("MCP endpoint returned an invalid SSE frame")
        message = decode("MCP message", frame[len(MCP_PREFIX):])
        result = message.get("result") if isinstance(message, dict) else None
        if isinstance(result, dict) and isinstance(result.get("tools"), list):
            tools = result["tools"]
    if not tools:
        raise AssertionError("MCP tools/list returned no tools")
    no_lease("MCP catalog", reply)


def check_facts(port, deadline):
    try:
        with closing(http.client.HTTPConnection(
                "127.0.0.1", port, timeout=lifecycle.remaining(deadline))) as conn:
            conn.request("GET", lifecycle.FACTS)
            with closing(conn.getresponse()) as response:
                if (response.status != 200
                        or response.getheader("Content-Type") != "text/event-stream"
                        or response.getheader("Cache-Control") != "no-store"
                        or not response.chunked):
                    raise AssertionError("Device Facts response headers were not preserved")
                if response.read(len(lifecycle.GAP)) != lifecycle.GAP:
                    raise AssertionError("Device Facts initial gap did not arrive")
                if response.isclosed() or conn.sock is None:
                    raise AssertionError("Device Facts stream closed before the initial gap")
    except (OSError, http.client.HTTPException) as error:
        raise AssertionError("Device Facts stream failed or was buffered") from error


def check_proxy(port, deadline):
    status, headers, html = fetch(port, "GET", "/", deadline)
    if status != 200 or "text/html" not in (headers.get("Content-Type") or "") or not html:
        raise AssertionError("built HTML was not served")
    no_lease("built HTML", html)

    match = re.search(rb'<script[^>]*\bsrc="([^"]+\.js)"', html)
    if not match:
        raise AssertionError("built HTML does not reference a JavaScript entry")
    script = match.group(1).decode("utf-8")
    if not script.startswith("/assets/"):
        raise AssertionError("unexpected JavaScript entry path")
    status, headers, javascript = fetch(port, "GET", script, deadline)
    if (status != 200 or "javascript" not in (headers.get("Content-Type") or "").lower()
            or not javascript):
        raise AssertionError("built JavaScript entry was not served")
    no_lease("built JavaScript", javascript)

    status, headers, deep = fetch(port, "GET", DEEP_PATH, deadline)
    if (status != 200 or "text/html" not in (headers.get("Content-Type") or "")
            or deep != html):
        raise AssertionError("deep navigation did not serve the built HTML bytes")
    no_lease("deep navigation", deep)

    for path in ("/v1/no-such-route", "/openapi/no-such-route"):
        lifecycle.missing_route(port, path, deadline)
    status, headers, private = fetch(port, "GET", "/mcp.json", deadline)
    if (status != 404 or "text/html" in (headers.get("Content-Type") or "")
            or private == html):
        raise AssertionError("/mcp.json must not be served by the web image")

    status, headers, openapi = fetch(port, "GET", "/openapi.json", deadline)
    if status != 200 or headers.get("Content-Type") != "application/openapi+json":
        raise AssertionError("OpenAPI was not proxied by the web image")
    spec = decode("OpenAPI", openapi)
    if not isinstance(spec, dict) or not isinstance(spec.get("paths"), dict):
        raise AssertionError("OpenAPI response has no paths")
    no_lease("OpenAPI", openapi)

    status, headers, openapi_yaml = fetch(port, "GET", "/openapi.yaml", deadline)
    if status != 200 or headers.get("Content-Type") != "application/openapi+yaml":
        raise AssertionError("OpenAPI YAML was not proxied by the web image")
    if decode("OpenAPI YAML", openapi_yaml) != spec:
        raise AssertionError("OpenAPI YAML does not match the JSON document")
    no_lease("OpenAPI YAML", openapi_yaml)

    status, headers, schema = fetch(
        port, "GET", "/schemas/AdapterRuntimeEvidenceBody.json", deadline)
    if status != 200 or headers.get("Content-Type") != "application/json":
        raise AssertionError("schema route was not proxied by the web image")
    if not isinstance(decode("runtime schema", schema), dict):
        raise AssertionError("runtime schema was not a JSON object")
    no_lease("runtime schema", schema)

    status, headers, docs = fetch(port, "GET", "/docs", deadline)
    if (status != 200 or "text/html" not in (headers.get("Content-Type") or "")
            or b'apiDescriptionUrl="/openapi.yaml"' not in docs):
        raise AssertionError("Hearth docs were not proxied with the expected OpenAPI URL")

    check_mcp(port, deadline)

    status, headers, adapter = fetch(port, "GET", "/v1/adapters/sim", deadline)
    if status != 200 or "application/json" not in (headers.get("Content-Type") or ""):
        raise AssertionError("adapter runtime was not served through the proxy")
    detail = decode("adapter", adapter)
    if detail.get("id") != "sim":
        raise AssertionError("unexpected adapter identity")
    no_lease("adapter runtime", adapter)

    check_facts(port, deadline)


def seed(port, deadline):
    def api(path, status=200, *, post=None):
        return lifecycle.document(port, path, deadline, status, post=post)

    if api("/healthz") != {"status": "ok"} or api("/readyz") != {"status": "ready"}:
        raise AssertionError("hearthd is not serving after startup")
    power, _ = lifecycle.simulator_ready(port, deadline)
    entity = power["id"]
    if power["state"]["value"] is not True:
        raise AssertionError("expected the simulator light to start on")

    path = f"/v1/entities/{entity}"
    body = {"operation": "set", "parameters": {"value": False}}
    reply = api(f"{path}/commands", post=body)
    command = reply["command_id"]
    observation = reply["observation_id"]
    if (not command.startswith("cmd_") or not observation.startswith("obs_")
            or observation == power["state"]["observation_id"]
            or reply["status"] != "satisfied" or reply["value"] is not False):
        raise AssertionError("light setup did not satisfy with a new Observation")
    record = api(f"/v1/commands/{command}")
    current = api(path)
    if (record["id"] != command or record["entity_id"] != entity
            or record["operation"] != "set" or record["parameters"]["value"] is not False
            or record["status"] != "satisfied" or record["outcome_observation_id"] != observation
            or current["id"] != entity or current["state"]["observation_id"] != observation
            or current["state"]["canonical"] is not False):
        raise AssertionError("setup Command and projected light State disagree")

    tile = {
        "type": "ToggleTile",
        "props": {
            "label": "Office light",
            "source": {"kind": "entity-state", "entity_id": entity, "entity_type": "hearth.power/v1"},
        },
    }
    definition = {
        "schema_version": 1,
        "catalog_version": "hearth.dashboard/v1",
        "title": "Office",
        "spec": {"root": "light", "elements": {"light": tile}},
    }
    saved = api("/v1/dashboards", 201, post={"definition": definition})
    if not saved["id"] or saved["revision"] != 1:
        raise AssertionError("expected a new Office dashboard")
    return saved["id"], entity


def browser(web, port, dashboard, entity):
    keys = ("PATH", "HOME", "XDG_CACHE_HOME", "GITHUB_ACTIONS",
            "PLAYWRIGHT_BROWSERS_PATH", "PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH")
    env = {key: os.environ[key] for key in keys if key in os.environ}
    args = ["node", "--import", "tsx", SCRIPT, f"http://127.0.0.1:{port}", dashboard, entity]
    child = subprocess.Popen(args, cwd=web, env=env, stdin=subprocess.DEVNULL, start_new_session=True)
    try:
        status = child.wait(timeout=BROWSER_TIMEOUT)
    except subprocess.TimeoutExpired:
        raise AssertionError(f"browser journey exceeded {BROWSER_TIMEOUT}s") from None
    finally:
        with suppress(ProcessLookupError):
            os.killpg(child.pid, signal.SIGKILL)
        if child.poll() is None:
            child.wait(timeout=5)
    if status:
        raise AssertionError(f"browser journey exited with status {status}")


def stop_daemon(container, timeout=STOP):
    with suppress(DockerError):
        docker("kill", "--signal", "TERM", container, timeout=timeout)
    try:
        return int(docker("wait", container, timeout=timeout))
    except (DockerError, ValueError):
        pass
    with suppress(DockerError):
        docker("kill", "--signal", "KILL", container, timeout=timeout)
    try:
        return int(docker("wait", container, timeout=timeout))
    except (DockerError, ValueError):
        return None


def remove_container(container):
    docker("rm", "-f", container, timeout=STOP)


def cleanup(relay, daemon, web, stopped):
    failure = None

    def attempt(action):
        nonlocal failure
        try:
            action()
        except Exception as error:
            if failure is None:
                failure = error

    if relay is not None:
        attempt(relay.close)
    if daemon is not None:
        if not stopped:
            attempt(lambda: stop_daemon(daemon, STOP))
        attempt(lambda: remove_container(daemon))
    if web is not None:
        attempt(lambda: remove_container(web))
    if failure is not None:
        raise failure


def run(args, config):
    verify_image(args.image, args.platform)
    verify_image(args.web_image, args.platform)
    prefix = f"hearth-browser-{uuid.uuid4().hex}"
    web_name = prefix + "-web"
    daemon_name = prefix + "-daemon"
    web_id = daemon_id = relay = None
    stopped = False
    try:
        web_id = docker("run", "-d", *web_options(args.web_image, args.platform, web_name))
        daemon_id = docker("run", "-d", *daemon_options(
            args.image, args.platform, daemon_name, web_id, config))
        relay = Relay(web_id)
        wait_ready(relay.port, time.monotonic() + START)
        verify_daemon(daemon_id)

        dashboard, entity = seed(relay.port, time.monotonic() + lifecycle.WATCHDOG)
        check_proxy(relay.port, time.monotonic() + lifecycle.WATCHDOG)
        browser(args.web.resolve(strict=True), relay.port, dashboard, entity)

        deadline = time.monotonic() + lifecycle.WATCHDOG
        with lifecycle.probe_deadline(deadline):
            if lifecycle.document(relay.port, "/readyz", deadline) != {"status": "ready"}:
                raise AssertionError("hearthd lost readiness during the journey")
        status = stop_daemon(daemon_id, STOP)
        stopped = True
        if status != 0:
            raise AssertionError(f"hearthd did not shut down cleanly (status {status})")
    finally:
        cleanup(relay, daemon_id, web_id, stopped)


def main(args):
    web = args.web.resolve(strict=True)
    if "await preview(" in (web / SCRIPT).read_text():
        raise RuntimeError("browser-dashboard-e2e.ts still starts Vite; use the direct hearthd journey")
    with tempfile.TemporaryDirectory(prefix="hearth-browser-") as directory:
        root = Path(directory).resolve()
        root.chmod(0o755)
        config = root / "hearthd.yaml"
        config.write_text(config_text())
        config.chmod(0o644)
        run(args, config)
    print("PASS browser")


if __name__ == "__main__":
    main(arguments().parse_args())
