"""Exercise a release hearthd and one synthetic Responses peer on IPv4 loopback."""
import argparse
from contextlib import ExitStack
import json
from pathlib import Path
import signal
import socket
import tempfile

import lifecycle
import model_peer as model
from model_peer import require


CONVERSATIONS = "/v1/agent/conversations"
STARTERS = "/v1/agent/starter-questions"


def event(stream, kind):
    header = stream.readline(256)
    require(header == f"event: {kind}\n".encode(), f"expected {kind}")
    line = stream.readline(16384)
    require(line.startswith(b"data: ") and stream.readline(2) == b"\n", "bad SSE frame")
    data = json.loads(line[6:])
    model.public(data)
    require(data["type"] == kind, "wrong SSE payload type")
    return data


def frame_sequence(stream, calls, reply):
    results = {}
    for key, name, args in calls:
        for phase in ("preparing", "started", "finished"):
            data = event(stream, "tool." + phase)
            require((data["call_id"], data["name"]) == (key, name), "wrong tool identity")
            if phase == "started":
                require(json.loads(data["arguments"]) == args, "wrong tool arguments")
            if phase == "finished":
                results[key] = data["result"]
    end = event(stream, "turn.finished")
    require(end.get("reply", "") == reply and
            end.get("tool_calls", []) == [name for _, name, _ in calls], "wrong turn result")
    require(not stream.read(1), "trailing turn events")
    return results


def check_tool(rows, call, result):
    assistant, tool = rows
    key, name, args = call
    entry, = assistant["calls"]
    require(assistant["role"] == "assistant" and assistant["tool_calls"] == [name]
            and (entry["id"], entry["name"], json.loads(entry["arguments"])) == call,
            "wrong persisted call")
    require((tool["role"], tool["tool_call_id"], tool["tool_name"], tool["content"])
            == ("tool", key, name, result), "wrong persisted tool result")


def exercise(port, deadline, script):
    lifecycle.simulator_ready(port, deadline)

    def api(path, status=200, post=None):
        data = lifecycle.document(port, path, deadline, status, post=post)
        model.public(data)
        return data

    def create():
        conversation = api(CONVERSATIONS, post={})
        return f"{CONVERSATIONS}/{conversation['id']}/messages"

    def start(stack, path, body):
        stream = lifecycle.request(stack, port, path + "/stream", deadline,
                                   "text/event-stream", post=body)
        event(stream, "turn.started")
        return stream

    def history(path):
        while True:
            page = api(path)
            if "turn" not in page:
                return page["messages"]
            require(page["turn"]["state"] == "running", "turn failed")

    lookup = create()
    with ExitStack() as stack:
        stream = start(stack, lookup, {"text": model.LOOKUP})
        results = frame_sequence(stream, [model.SEARCH, model.GET], model.REPLY)
    require(results == script.outputs, "SSE differs from continued model input")
    runtime = api("/v1/adapters/sim")["health"]["runtime"]
    require(json.loads(results["read"])["health"]["runtime"] ==
            {key: runtime[key] for key in ("status", "software_name", "software_version")},
            "tool runtime differs from public simulator metadata or exposes private fields")
    rows = history(lookup)
    require(len(rows) == 6 and rows[0]["role"] == "user" and rows[0]["content"] == model.LOOKUP
            and rows[-1]["role"] == "assistant" and rows[-1]["content"] == model.REPLY,
            "incomplete lookup history")
    check_tool(rows[1:3], model.SEARCH, results["search"])
    check_tool(rows[3:5], model.GET, results["read"])

    ask = create()
    with ExitStack() as stack:
        stream = start(stack, ask, {"text": model.ASK})
        require(frame_sequence(stream, [model.QUESTION], "") == {"choice": model.SHOWN},
                "question was not shown")
    shown = history(ask)
    require(len(shown) == 3 and shown[0]["content"] == model.ASK, "wrong question history")
    check_tool(shown[1:], model.QUESTION, model.SHOWN)
    pick = {"text": model.PICK, "answer": {"call_id": "choice", "selected": ["lamps"]}}
    with ExitStack() as stack:
        frame_sequence(start(stack, ask, pick), [], model.ANSWER)
    answered = history(ask)
    require(len(answered) == 5 and answered[:3] == shown and answered[3]["role"] == "user"
            and answered[3]["answer"] == pick["answer"] and answered[3]["content"] == model.PICK
            and answered[4]["content"] == model.ANSWER, "answer was not persisted")
    problem = api(ask, 400, post=pick)
    require(problem["detail"] == "this question is no longer open" and
            api(ask)["messages"] == answered, "answer consumed twice")

    detached = create()
    with ExitStack() as stack:
        start(stack, detached, {"text": model.DETACH})
        require(script.admitted.wait(lifecycle.remaining(deadline)), "missing model admission")
        live = api(detached)
        require(live["turn"]["state"] == "running" and
                live["messages"][0]["content"] == model.DETACH, "missing live turn")
    # The model cannot finish until the HTTP client has closed both response and socket.
    script.detached.set()
    saved = history(detached)
    require([(r["role"], r["content"]) for r in saved] ==
            [("user", model.DETACH), ("assistant", model.COMMITTED)], "lost detached turn")

    refreshed = api(STARTERS + "/refresh", post={})
    require(refreshed["enabled"] is True and refreshed["generated_at"] and
            refreshed["starter_questions"] == model.STARTERS[:4] and api(STARTERS) == refreshed,
            "manual refresh did not cache the first four starters")
    return {lookup: rows, ask: answered, detached: saved}


def journey(binary, root):
    with model.model_peer() as (peer, script):
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            port = sock.getsockname()[1]
        config = root / "hearthd.yaml"
        config.write_text(
            f"http_addr: 127.0.0.1:{port}\nsqlite_path: {root / 'agent.db'}\n"
            "household_timezone: UTC\n"
            + lifecycle.SIMULATOR
            + f"agent:\n  base_url: http://127.0.0.1:{peer}\n  starter_questions: {{enabled: true}}\n"
        )

        def start(port, deadline):
            return exercise(port, deadline, script)

        def reopen(port, deadline):
            for path, rows in saved.items():
                page = lifecycle.document(port, path, deadline)
                model.public(page)
                require("turn" not in page and page["messages"] == rows, "history changed on restart")

        saved, logs = lifecycle.run("agent", binary, config, "--create", stop=signal.SIGTERM,
                                    port=port, simulator=start)
        _, restart = lifecycle.run("agent restart", binary, config, stop=signal.SIGTERM,
                                   port=port, simulator=reopen)
        require(model.PRIVATE.encode() not in logs + restart, "private reasoning logged")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    args = parser.parse_args()
    with tempfile.TemporaryDirectory(prefix="hearth-agent-") as directory:
        journey(args.binary.resolve(strict=True), Path(directory).resolve())
