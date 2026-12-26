"""Agent SSE preflight over real HTTP, against a fresh empty release."""

from contextlib import closing, contextmanager
from http.client import HTTPConnection, HTTPException, HTTPResponse

from lifecycle import remaining
from public_contracts import expect
from public_limits import JSON, MIB, PING


PATH = "/v1/agent/conversations/aconv_01950000000070008000000000000001/messages/stream"
MESSAGE = b'{"text":"hello"}'
MISSING = "agent conversation not found"
INVALID = "invalid JSON body"
REQUIRED = "agent message text is required"
LARGE = "request body is too large"


def check_reply(headers, body, detail, allow=None):
    expect("Allow", headers.get("Allow"), allow)
    for name in ("Cache-Control", "X-Accel-Buffering", "Link"):
        expect(name, headers.get(name), None)
    expect("body", body, detail)


def error(detail):
    return '{"error":"' + detail + '"}\n'


def wire(host, port, deadline, framing, payload, status, detail, *, after_mcp=False):
    with closing(HTTPConnection(host, port, timeout=min(4, remaining(deadline)))) as conn:
        conn.connect()
        sock = conn.sock
        if after_mcp:
            conn.request("POST", "/mcp", PING.rjust(4 * MIB),
                         {**JSON, "Mcp-Protocol-Version": "2025-06-18"})
            with conn.getresponse() as response:
                expect("MCP status", response.status, 200)
                expect("MCP Content-Type", response.getheader("Content-Type"), "text/event-stream")
                expect("MCP Connection", response.getheader("Connection"), "keep-alive")
                expect("MCP body", response.read().decode(),
                       'event: message\ndata: {"jsonrpc":"2.0","id":3,"result":{}}\n\n')
            if conn.sock is not sock:
                raise AssertionError("MCP closed the persistent connection")

        # Write directly so the client cannot reconnect or finish a withheld body.
        authority = f"[{host}]" if ":" in host else host
        for fragment in (f"POST {PATH} HTTP/1.1\r\nHost: {authority}:{port}\r\nContent-T",
                         "ype: application/json\r\n", framing[:5], framing[5:], "\r\n\r", "\n"):
            sock.sendall(fragment.encode("ascii"))
        sock.sendall(payload)
        with HTTPResponse(sock) as response:
            response.begin()
            body = response.read().decode()
            expect("wire response", (response.status, response.getheader("Content-Type"), body),
                   (status, "application/json", error(detail)))
            check_reply(response.headers, body, error(detail))


def check_stream(fetch, host, port, deadline):
    failures = []

    @contextmanager
    def case(label):
        try:
            yield
        except (AssertionError, OSError, HTTPException, UnicodeError) as exc:
            failures.append(f"{label}: {exc}")

    for method, status, media, body in (
        ("OPTIONS", 204, None, ""),
        ("GET", 405, "application/json", '{"message":"Method Not Allowed"}\n'),
    ):
        with case(method):
            headers, actual = fetch(method, PATH, status, media)
            check_reply(headers, actual, body, "OPTIONS, POST")

    for label, data, headers, status, detail in (
        ("zero length", b"", {**JSON, "Content-Length": "0"}, 400, REQUIRED),
        ("malformed", b"{", JSON, 400, INVALID),
        ("trailing JSON", MESSAGE + b"{}", JSON, 400, INVALID),
        ("wrong type", b'{"text":1}', JSON, 400, INVALID),
        ("unsupported media", MESSAGE, {"Content-Type": "text/plain"}, 400, INVALID),
        ("blank", b'{"text":"  "}', JSON, 400, REQUIRED),
        ("long", b'{"text":"' + b"x" * 4001 + b'"}', JSON, 400,
         "agent message text must be at most 4000 characters"),
        ("lookup", MESSAGE, {"Content-Type": "application/json; charset=utf-8"}, 404, MISSING),
        ("inclusive", MESSAGE.rjust(MIB), JSON, 404, MISSING),
    ):
        with case(label):
            response, body = fetch("POST", PATH, status, "application/json", headers, data, label)
            check_reply(response, body, error(detail))

    chunked = "Transfer-Encoding: chunked"
    full = (b"80000\r\n" + b" " * (MIB // 2) + b"\r\n80000\r\n"
            + MESSAGE.rjust(MIB // 2) + b"\r\n")
    oversized = f"Content-Length: {MIB + 1}"
    for label, framing, payload, status, detail in (
        ("fragmented", f"Content-Length: {len(MESSAGE)}", MESSAGE, 404, MISSING),
        ("empty chunked", chunked, b"0\r\n\r\n", 400, INVALID),
        ("inclusive chunked", chunked, full + b"0\r\n\r\n", 404, MISSING),
        ("withheld byte", chunked, full + b"1\r\n", 413, LARGE),
        ("withheld body", oversized, b"", 413, LARGE),
    ):
        with case(label):
            wire(host, port, deadline, framing, payload, status, detail)
    with case("MCP then stream"):
        wire(host, port, deadline, oversized, b"", 413, LARGE, after_mcp=True)
    if failures:
        raise AssertionError(f"{PATH}:\n" + "\n".join(failures))
