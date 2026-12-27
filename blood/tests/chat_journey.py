"""Synthetic v0.46 Chat Completions journeys against a local hearthd binary."""

import argparse
from contextlib import closing
from http.client import HTTPConnection
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
from pathlib import Path
import signal
import socket
import subprocess
import tempfile
from threading import Event, Thread

HOST = "127.0.0.1"
API = "/v1/agent/conversations"
KEY = "synthetic-chat-only"
PRIVATE = "private-fixture-"
ARGS = '{"query":"select:compose_view"}'
WAIT = 10


def check(condition, detail):
    if not condition:
        raise AssertionError(detail)


class Chat(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_POST(self):
        try:
            self.connection.settimeout(WAIT)
            raw = self.rfile.read(int(self.headers["Content-Length"]))
            body = json.loads(raw)
            self.server.requests.append((self.path, self.headers, raw))
            last = body["messages"][-1]
            prompt = last["content"]
            attempt = len(self.server.requests)
            if attempt == 1 or (attempt == 3 and last["role"] == "tool") or prompt == "No retry":
                self.send_response(429 if attempt == 1 else 503)
                if prompt == "No retry":
                    self.send_header("x-should-retry", "false")
                else:
                    self.send_header("Retry-After-Ms", "1")
                self.send_header("Content-Type", "application/json")
                self.end_headers()
                self.wfile.write(b'{"error":{"message":"private-fixture-limit"}}')
                return
            self.send_response(200)
            self.send_header("Content-Type", "text/event-stream")
            self.end_headers()
            self.delta(role="assistant", reasoning_content=PRIVATE + "trace")
            if last["role"] == "tool":
                self.delta(content="Found.")
            elif prompt in ("Search", "Wrong finish"):
                self.delta(tool_calls=[dict(index=0, id="call_search", type="function",
                                            function=dict(name="tool_search", arguments=ARGS[:12]))])
                self.delta(tool_calls=[dict(index=0, function=dict(arguments=ARGS[12:]))])
                self.finish_stream("tool_calls" if prompt == "Search" else "stop")
                return
            elif prompt == "Truncate":
                self.delta(content="unfinished")
                return
            elif prompt == "Hold":
                self.delta(content="Still ")
                self.server.arrived.set()
                check(self.server.release.wait(2 * WAIT), "held turn never released")
                self.delta(content="here.")
            else:
                self.delta(content=prompt + " done.")
            self.finish_stream("stop")
        except Exception as exc:
            self.server.errors.append(exc)
            self.server.arrived.set()

    def delta(self, finish=None, **fields):
        choice = dict(index=0, delta=fields, finish_reason=finish)
        chunk = json.dumps(dict(id="fixture", choices=[choice]))
        self.wfile.write(f"data: {chunk}\n\n".encode())

    def finish_stream(self, reason):
        self.delta(reason)
        self.wfile.write(b"data: [DONE]\n\n")


def post(port, path, text):
    conn = HTTPConnection(HOST, port, timeout=WAIT)
    conn.request("POST", path, json.dumps({"text": text}), {"Content-Type": "application/json"})
    return conn


def document(conn, schema, status=200):
    schema_objects = []

    def unique_object(pairs):
        obj = dict(pairs)
        check(len(obj) == len(pairs), "duplicate JSON field")
        if "$schema" in obj:
            schema_objects.append(obj)
        return obj

    with conn.getresponse() as response:
        raw = response.read().decode()
        check(response.status == status, (response.status, raw[:300]))
        check(PRIVATE not in raw and "reasoning_content" not in raw, "private model data exposed")
        value = json.loads(raw, object_pairs_hook=unique_object)
        path = f"/schemas/{schema}.json"
        check(response.headers.get_all("Link") == [f'<{path}>; rel="describedBy"'],
              f"expected schema link for {schema}")
        check(len(schema_objects) == 1 and schema_objects[0] is value
              and value["$schema"] == f"http://{HOST}:{conn.port}{path}",
              f"expected one top-level $schema for {schema}")
        del value["$schema"]
        return value


def journey(port, peer, provider, prefix):
    def api(path, schema="HistoryBody", method="GET"):
        with closing(HTTPConnection(HOST, port, timeout=WAIT)) as conn:
            conn.request(method, path)
            return document(conn, schema)

    def send(path, prompt, status=200):
        with closing(post(port, path, prompt)) as conn:
            return document(conn, "TurnBody" if status == 200 else "ErrorModel", status)

    check(api("/v1/agent/starter-questions", "StarterQuestionsBody")["enabled"] is False, "starters enabled")
    main, other = [api(API, "ConversationBody", "POST")["id"] for _ in range(2)]
    check(main != other, "duplicate conversation")
    path = f"{API}/{main}/messages"
    parallel = f"{API}/{other}/messages"
    result = send(path, "Search")
    check(result == {"reply": "Found.", "tool_calls": ["tool_search"]}, result)
    check(len(peer.requests) == 4, "expected one retry per generation")
    first, retry, continued, replay = [entry[2] for entry in peer.requests]
    check(first == retry, "retry changed request")
    check(continued == replay, "retry changed continuation bytes")
    continuation = json.loads(continued)
    check([m["role"] for m in continuation["messages"]].count("tool") == 1, "duplicate tool result")
    assistant, tool = continuation["messages"][-2:]
    call, = assistant["tool_calls"]
    check(assistant["role"] == "assistant" and assistant["reasoning_content"] == PRIVATE + "trace"
          and call["id"] == "call_search" and call["type"] == "function"
          and call["function"] == {"name": "tool_search", "arguments": ARGS}, assistant)
    check(tool["role"] == "tool" and tool["tool_call_id"] == call["id"]
          and json.loads(tool["content"]) == {"matches": ["compose_view"]}, tool)
    completed = api(path)
    check("turn" not in completed, "search still active or failed")
    rows = completed["messages"]
    check([row["role"] for row in rows] == ["user", "assistant", "tool", "assistant"]
          and rows[1]["calls"] == [dict(id="call_search", name="tool_search", arguments=ARGS)]
          and rows[2]["tool_call_id"] == "call_search" and rows[2]["content"] == tool["content"]
          and rows[3]["content"] == "Found.", rows)

    # Detach after admission, while the peer still owns the end of the answer.
    with closing(post(port, path + "/stream", "Hold")) as conn, conn.getresponse() as stream:
        check(stream.status == 200 and stream.headers.get_content_type() == "text/event-stream",
              stream.status)
        check(stream.readline().strip() == b"event: turn.started", "missing start event")
        check(peer.arrived.wait(WAIT), "provider never received held turn")
    with closing(post(port, path, "Queued")) as queued:
        try:
            check(send(parallel, "Independent")["reply"] == "Independent done.", "parallel turn")
            running = api(path)
            check(running["turn"]["state"] == "running" and "Queued" not in str(running)
                  and len(peer.requests) == 6, "same conversation overtook detached turn")
        finally:
            peer.release.set()
        check(document(queued, "TurnBody")["reply"] == "Queued done.", "queued turn failed")
    history = api(path)["messages"]
    check([m["content"] for m in history[4:]] ==
          ["Hold", "Still here.", "Queued", "Queued done."], history)
    for prompt in ("Truncate", "Wrong finish", "No retry"):
        prior = api(parallel)["messages"]
        before = len(peer.requests)
        problem = send(parallel, prompt, 502)
        check(problem["detail"] == "agent model call failed" and len(peer.requests) == before + 1,
              (prompt, problem))
        failed = api(parallel)
        check(failed["turn"]["state"] == "failed" and "unfinished" not in str(failed)
              and all(m["role"] != "tool" for m in failed["messages"]), failed)

        if prompt == "No retry":
            check(failed["turn"]["prompt"] == prompt and failed["turn"]["error"] == "agent turn failed"
                  and failed["messages"][:-1] == prior and failed["messages"][-1]["role"] == "user"
                  and failed["messages"][-1]["content"] == prompt, "unexpected failed turn history")

    go = provider == "opencode-go"
    model = "deepseek-v4.1-flash" if go else "accounts/fireworks/routers/deepseek-v4p1-flash-1017-ultrafast"
    expected = [main] * 5 + [other, main, other, other, other]
    check(len(peer.requests) == len(expected), "unexpected provider request count")
    for index, (url, headers, raw) in enumerate(peer.requests):
        body = json.loads(raw)
        session = expected[index]
        check(url == prefix.rstrip("/") + "/chat/completions", url)
        check(headers.get_all("Authorization") == ["Bearer " + KEY]
              and headers.get("User-Agent") == "hearth/1.0"
              and headers.get_all("X-Opencode-Session") == ([session] if go else None)
              and headers.get_all("X-Session-Affinity") == (None if go else [session]),
              f"{provider} request {index}: identity or affinity")
        check(body["model"] == model and body["stream"] is True
              and body["stream_options"]["include_usage"] is True
              and body["reasoning_effort"] == ("max" if go else "none")
              and not {"service_tier", "reasoning", "input", "store"} & body.keys(),
              f"{provider} request {index}: controls")
        names = {t["function"]["name"] for t in body["tools"]}
        check({"skill", "tool_search"} <= names and all(
            t["type"] == "function" and t["function"]["strict"] is False for t in body["tools"]
        ), names)
        check(("compose_view" in names) == (session == main and index >= 2), names)
        messages = body["messages"]
        if index == 4:
            check(messages[-2]["reasoning_content"] == PRIVATE + "trace"
                  and messages[-2]["content"] == "Found.", "lost final reasoning")
        if index == 6:
            check(messages[-2]["content"] == "Still here.", "stale queued history")
        if session == other:
            check("Found." not in str(messages) and "Still here." not in str(messages),
                  "cross-conversation history")


def run(binary, root, peer, provider):
    go = provider == "opencode-go"
    prefix = "/gateway/go/v1/" if go else "/inference/v1"
    variable = "HEARTH_OPENCODE_GO_API_KEY" if go else "HEARTH_FIREWORKS_API_KEY"
    with socket.socket() as sock:
        sock.bind((HOST, 0))
        port = sock.getsockname()[1]
    config = root / "hearthd.yaml"
    config.write_text(
        f"http_addr: {HOST}:{port}\nsqlite_path: chat.db\nhousehold_timezone: UTC\nadapters: []\n"
        f"agent:\n  provider: {provider}\n  base_url: http://{HOST}:{peer.server_port}{prefix}\n"
        f"  reasoning_effort: {'max' if go else 'none'}\n  starter_questions: {{enabled: false}}\n"
    )
    env = {"HOME": str(root), "TMPDIR": str(root), variable: KEY}
    with subprocess.Popen([binary, "--config", config, "--create"], cwd=root, env=env,
                          stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL,
                          stderr=subprocess.PIPE) as child:
        logs = bytearray()
        try:
            signal.alarm(45)
            for line in child.stderr:
                logs.extend(line)
                if line == b"hearthd: ready\n":
                    break
            else:
                raise AssertionError(f"{provider} startup: {logs[-500:]!r}")
            journey(port, peer, provider, prefix)
        finally:
            signal.alarm(0)
            peer.release.set()
            child.terminate()
            try:
                logs.extend(child.communicate(timeout=WAIT)[1])
            except subprocess.TimeoutExpired:
                child.kill()
                child.wait()
                raise
            if peer.errors:
                raise peer.errors[0]
        check(child.returncode == 0 and (root / "chat.db").is_file(), "shutdown or SQLite")
        check(KEY.encode() not in logs and PRIVATE.encode() not in logs, "private diagnostics")


def expired(signum, frame):
    raise TimeoutError("chat journey watchdog")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    binary = parser.parse_args().binary.resolve(strict=True)
    signal.signal(signal.SIGALRM, expired)
    for provider in ("opencode-go", "fireworks"):
        with tempfile.TemporaryDirectory(prefix="hearth-chat-") as directory, \
                ThreadingHTTPServer((HOST, 0), Chat) as peer:
            peer.requests, peer.errors = [], []
            peer.arrived, peer.release = Event(), Event()
            thread = Thread(target=peer.serve_forever, args=(0.05,))
            thread.start()
            try:
                run(binary, Path(directory).resolve(), peer, provider)
            finally:
                peer.shutdown()
                thread.join()
            print(f"{provider}: chat journey passed")


if __name__ == "__main__":
    main()
