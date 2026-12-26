"""Synthetic OpenAI Responses peer for the public Agent journey."""
from contextlib import contextmanager
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
from threading import Event, Lock, Thread

import lifecycle


LOOKUP = "Which adapter is online?"
REPLY = "The simulator is online."
ASK = "Which lights should I choose?"
PICK = "Lamps only"
ANSWER = "You chose the lamps."
DETACH = "Finish in the background."
COMMITTED = "Background reply committed."
PRIVATE = "synthetic-private-reasoning"
SHOWN = "Question shown. End your reply; the person's answer arrives as their next message."
STARTERS = [{"title": topic, "prompt": f"What changed with {topic}?"}
            for topic in ("Lights", "Covers", "Power", "Temperature", "Weather", "Humidity")]
SEARCH = ("search", "tool_search", {"query": "select:get_adapter"})
GET = ("read", "get_adapter", {"adapter_id": "sim"})
QUESTION = ("choice", "ask_user", {
    "question": "Which lights?",
    "options": [{"id": "lamps", "label": PICK}, {"id": "all", "label": "All lights"}],
})


def require(ok, message):
    if not ok:
        raise AssertionError(message)


def public(value):
    text = json.dumps(value).lower()
    for token in (PRIVATE, lifecycle.KEY, "encrypted_content", "continuation", "lease_expires",
                  "last_heartbeat_at", "lease_id", "lease_token", "reasoning_content",
                  "hearth_responses_output", "api_key", "://"):
        require(token not in text, "private data in public projection")


def call_items(call):
    key, name, arguments = call
    return [{"type": "reasoning", "id": f"rs_{key}", "encrypted_content": PRIVATE},
            {"type": "function_call", "id": f"fc_{key}", "call_id": key,
             "name": name, "arguments": json.dumps(arguments), "status": "completed"}]


def result(items, call):
    require(items[:2] == call_items(call), "lost private Responses continuation")
    row = items[2]
    require(row["type"] == "function_call_output" and row["call_id"] == call[0],
            "unpaired tool output")
    public(row["output"])
    return row["output"]


class Script:
    def __init__(self):
        self.lock = Lock()
        self.count = 0
        self.errors = []
        self.admitted = Event()
        self.detached = Event()
        self.outputs = {}

    def respond(self, body):
        with self.lock:
            self.count += 1
            step = self.count
        require(body["stream"] is True and body["store"] is False and
                body["model"] == "gpt-5.6-luna" and
                body["include"] == ["reasoning.encrypted_content"], "Responses settings")
        rows = body["input"]
        require(rows[0]["role"] == "system" and rows[0]["content"], "missing system prompt")
        tools = {t["name"]: t for t in body["tools"]}
        if step == 7:
            require(not tools and len(rows) == 2 and "Local time:" in rows[1]["content"]
                    and "starter questions" in rows[0]["content"], "starter digest")
            return json.dumps({"starter_questions": STARTERS})
        require(1 <= step <= 6, "unexpected model request")
        require({"tool_search", "ask_user"} <= tools.keys() and
                ("get_adapter" in tools) == (step in (2, 3)), "incorrect tool activation")
        for tool in tools.values():
            require(tool["type"] == "function" and tool["strict"] is False
                    and tool["parameters"]["type"] == "object", "invalid function schema")
        prompt = (LOOKUP, LOOKUP, LOOKUP, ASK, ASK, DETACH)[step - 1]
        require(rows[1] == {"role": "user", "content": prompt} and
                len(rows) == (2, 5, 8, 2, 6, 2)[step - 1], "unexpected model history")
        if step in (2, 3):
            self.outputs["search"] = result(rows[2:], SEARCH)
            require(json.loads(self.outputs["search"]) == {"matches": ["get_adapter"]},
                    "tool_search did not select get_adapter")
        if step == 3:
            self.outputs["read"] = result(rows[5:], GET)
            adapter = json.loads(self.outputs["read"])
            runtime = adapter["health"]["runtime"]
            require(adapter["adapter_id"] == "sim" and runtime["status"] == "online"
                    and runtime["software_name"] and runtime["software_version"],
                    "missing live simulator metadata")
        if step == 5:
            require(result(rows[2:], QUESTION) == SHOWN and
                    rows[-1] == {"role": "user", "content": PICK}, "question continuation")
        if step == 6:
            self.admitted.set()
            require(self.detached.wait(lifecycle.WATCHDOG), "client never detached")
        return (SEARCH, GET, REPLY, QUESTION, ANSWER, COMMITTED)[step - 1]


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"
    timeout = lifecycle.WATCHDOG

    def log_message(self, *args):
        pass

    def event(self, kind, **fields):
        data = json.dumps(dict(type=kind, **fields))
        frame = f"event: {kind}\ndata: {data}\n\n".encode()
        for part in (frame[:3], frame[3:-3]):
            self.wfile.write(b"%x\r\n" % len(part) + part + b"\r\n")
        suffix = b"0\r\n\r\n" if kind == "response.completed" else b""
        self.wfile.write(b"3\r\n" + frame[-3:] + b"\r\n" + suffix)

    def do_POST(self):
        self.close_connection = True
        try:
            require(self.path == "/responses" and
                    self.headers.get("Accept") == "text/event-stream" and
                    "X-Opencode-Session" not in self.headers and
                    "X-Session-Affinity" not in self.headers and
                    self.headers.get("Authorization") == f"Bearer {lifecycle.KEY}" and
                    self.headers.get_content_type() == "application/json", "model HTTP headers")
            size = int(self.headers["Content-Length"])
            require(0 < size <= 1048576, "model body size")
            raw = self.rfile.read(size)
            require(lifecycle.KEY.encode() not in raw, "credential in model body")
            reply = self.server.script.respond(json.loads(raw))
            self.send_response(200)
            self.send_header("Content-Type", "text/event-stream")
            self.send_header("Transfer-Encoding", "chunked")
            self.send_header("Connection", "close")
            self.end_headers()
            if isinstance(reply, tuple):
                output = call_items(reply)
                self.event("response.output_item.added", output_index=1,
                           item=dict(output[1], arguments="", status="in_progress"))
            else:
                output = [{"type": "message", "role": "assistant", "status": "completed",
                           "content": [{"type": "output_text", "text": reply}]}]
            self.event("response.completed", response={"status": "completed", "output": output})
        except Exception as error:
            self.server.script.errors.append(error)


@contextmanager
def model_peer():
    script = Script()
    with ThreadingHTTPServer(("127.0.0.1", 0), Handler) as server:
        server.daemon_threads = False
        server.script = script
        thread = Thread(target=server.serve_forever)
        thread.start()
        try:
            yield server.server_port, script
        finally:
            script.detached.set()
            server.shutdown()
            thread.join(lifecycle.WATCHDOG)
            server.server_close()
            require(not thread.is_alive(), "peer shutdown timeout")
            if script.errors:
                raise script.errors[0]
    require(script.count == 7, "wrong model request count")
