"""Run the release binary against the unified scripted simulator fixture only."""

import argparse
from contextlib import closing, contextmanager
import http.client
import json
from pathlib import Path
import re
import socket
import subprocess
import tempfile
from threading import Thread
import time
from urllib.parse import urlencode

from lifecycle import FACTS, GAP, READY, probe_deadline, remaining
from public_contracts import client
from simulation_controls import device_details, exercise, inventory, require
from tool_roundtrip import tool_client


class Client:
    def __init__(self, port, deadline):
        self.port = port
        self.deadline = deadline

    @contextmanager
    def response(self, path, method, body, status, headers=None):
        with closing(http.client.HTTPConnection(
            "127.0.0.1", self.port, timeout=remaining(self.deadline)
        )) as conn:
            if body is not None:
                headers = {"Content-Type": "application/json"}
                body = json.dumps(body)
            conn.request(method, "/v1/" + path, body, headers or {})
            with conn.getresponse() as reply:
                require(reply.status == status, f"{method} {path}: {reply.status}, expected {status}")
                yield reply

    def __call__(self, path, method="GET", body=None, status=200):
        with self.response(path, method, body, status) as reply:
            if status == 204:
                require(not reply.read(), "unexpected release body")
                return
            media = "application/problem+json" if status >= 400 and not path.startswith("sim/") else "application/json"
            require(reply.headers.get_content_type() == media, path)
            check_schema = path.startswith(("sim/", "commands/")) or path.endswith("/commands")
            schemas = []

            def unique_object(pairs):
                obj = dict(pairs)
                require(len(obj) == len(pairs), f"{path}: duplicate field")
                if "$schema" in obj and check_schema:
                    schemas.append(obj)
                return obj

            value = json.load(reply, object_pairs_hook=unique_object)
            link = reply.getheader("Link")
            if schemas or (link is not None and check_schema):
                match = re.fullmatch(r'<(/schemas/[A-Za-z][A-Za-z0-9_]*\.json)>; rel="describedBy"', link or "")
                require(not path.startswith("sim/") and match and len(schemas) == 1
                        and schemas[0] is value and value["$schema"] == f"http://127.0.0.1:{self.port}{match[1]}",
                        f"{path}: invalid schema metadata")
                del value["$schema"]
            require("synthetic-only" not in json.dumps(value), "response exposed a credential")
            return value

    def items(self, path, **params):
        rows, seen = [], set()
        while True:
            page = self(path + "?" + urlencode(dict(params, limit=17)))
            rows.extend(page["items"])
            cursor = page.get("next_cursor")
            if not cursor:
                return rows
            require(cursor not in seen and page["items"], f"{path}: stalled pagination")
            seen.add(cursor)
            params["cursor"] = cursor

    @contextmanager
    def facts(self, previous=None):
        headers = {"Accept": "text/event-stream"}
        if previous is not None:
            headers["Last-Event-ID"] = str(previous)
        with self.response(FACTS.removeprefix("/v1/"), "GET", None, 200, headers) as stream:
            require(stream.headers.get_content_type() == "text/event-stream"
                    and stream.read(len(GAP)) == GAP, "missing connected gap")
            yield stream


def drain_output(stream):
    for _ in stream:
        pass


def fixture(template):
    """Accept only the scripted fixture's envelope; leave nested settings to hearthd."""
    lines = template.splitlines()
    header = []
    for start, raw in enumerate(lines):
        line = raw.partition("#")[0].rstrip()
        if line == "adapters:":
            break
        if line:
            header.append(line)
    else:
        raise AssertionError("missing adapters")
    require(header.count("household_timezone: UTC") == 1, "require UTC fixture")
    settings = []
    for line in header:
        if line.startswith(("http_addr:", "sqlite_path:")):
            settings.append(line)
        elif line != "household_timezone: UTC":
            require(line.startswith(("agent:", "  ")), "unexpected fixture setting")
    agent = "\n".join(line for line in header if line.startswith(("agent:", "  ")))
    url = r"""["']?https://127\.0\.0\.1:1["']?"""
    questions = r"starter_questions: *\{ *enabled: +false *\}"
    inline = rf"agent: *\{{ *base_url: +{url} *, *{questions} *\}}"
    block = rf"agent:\n  base_url: +{url}\n  (?:{questions}|starter_questions:\n    enabled: +false)"
    require(re.fullmatch(inline, agent) or re.fullmatch(block, agent),
            "require loopback agent with starter_questions disabled")

    ids = []
    for raw in lines[start + 1:]:
        line = raw.partition("#")[0].rstrip()
        if not line or line.startswith("      "):
            continue
        if line == "  - kind: simulator":
            ids.append(None)
        elif line.startswith("    adapter_id: ") and ids and ids[-1] is None:
            ids[-1] = line.split(": ", 1)[1].strip("\"'")
        else:
            require(line in ("    settings:", "    settings: {}") and ids and ids[-1],
                    "only scripted simulator adapters allowed")
    require(len(ids) == 5 and set(ids) == {
        "sim-healthy", "sim-unhealthy", "sim-rejecting", "sim-timeout", "sim-unavailable"
    }, "expected the five scripted simulator IDs")
    # Emit unambiguous YAML even for compact flow mappings without a space before '{'.
    return "\n".join(settings + [
        "household_timezone: UTC", "agent:", "  base_url: https://127.0.0.1:1",
        "  starter_questions: {enabled: false}",
    ] + lines[start:]) + "\n"


def run(binary, template, root):
    template = fixture(template)
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        port = sock.getsockname()[1]
    config = root / "scripted.yaml"
    database = root / "hearth.sqlite"
    for key, marker, value in (
        ("http_addr", "@HTTP_PORT@", str(port)),
        ("sqlite_path", "@SQLITE_PATH@", str(database)),
    ):
        prefix = "127.0.0.1:" if key == "http_addr" else ""
        if marker not in template:
            template = f"{key}: {prefix}{marker}\n" + template
        template = template.replace(marker, value)
        lines = [line for line in template.splitlines() if line.startswith(key + ":")]
        require(len(lines) == 1 and lines[0].split(":", 1)[1].strip().strip("\"'") == prefix + value,
                f"fixture requires {key}: {prefix}{marker} or omitted setting")
    config.write_text(template)
    env = {"HOME": str(root), "TMPDIR": str(root), "HEARTH_OPENAI_API_KEY": "synthetic-only"}
    deadline = time.monotonic() + 90
    with subprocess.Popen([binary, "--config", config, "--create"], cwd=root, env=env,
                          stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL,
                          stderr=subprocess.PIPE) as child:
        try:
            with probe_deadline(deadline):
                for line in child.stderr:
                    if line == READY:
                        break
                else:
                    raise AssertionError("hearthd exited before ready")
                drain = Thread(target=drain_output, args=(child.stderr,), daemon=True)
                drain.start()
                require(database.is_file(), "missing isolated SQLite database")
            waiting = ["Core Entity inventory"]
            limit = min(deadline, time.monotonic() + 10)
            try:
                with probe_deadline(limit):
                    index = inventory(Client(port, limit), waiting)
            except TimeoutError as error:
                raise AssertionError(f"inventory watchdog: missing {waiting[0]}") from error
            with probe_deadline(deadline):
                api = Client(port, deadline)
                exercise(api, index)
                device_details(api, tool_client(client(port, deadline)), index)
                child.terminate()
                require(child.wait(timeout=10) == 0, "unclean shutdown")
                drain.join()
        finally:
            if child.poll() is None:
                child.kill()
                child.wait()


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    parser.add_argument("--config", type=Path, required=True)
    args = parser.parse_args()
    with tempfile.TemporaryDirectory() as directory:
        run(args.binary.resolve(strict=True), args.config.read_text(), Path(directory).resolve())
    print("scripted simulator journey passed")
