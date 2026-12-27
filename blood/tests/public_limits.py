"""Check transport limits at the HTTP socket boundary."""

from public_contracts import expect


PING = b'{"jsonrpc":"2.0","id":3,"method":"ping"}'
MIB = 1024 * 1024
JSON = {"Content-Type": "application/json", "Accept": "application/json, text/event-stream"}


def check_limits(request, fetch):
    # Leading whitespace puts the required JSON at the very end of the body.
    note = b'{"jsonrpc":"2.0","method":"notifications/initialized"}'
    headers, body = fetch("POST", "/mcp", 202, None, JSON, note.rjust(4 * MIB), "4 MiB")
    expect("notification length", headers.get("Content-Length"), "0")
    expect("notification body", body, "")

    for path in ("/mcpx", "/v1/entities/mcp/commands"):
        # Compare routing/validation with the same small payload at the inclusive limit.
        with request("POST", path, JSON, b"{}") as response:
            status = response.status
            if status not in (400, 404, 422):
                raise AssertionError(f"{path}: unexpected baseline {status}")
            response.read()
        with request("POST", path, JSON, b"{}".rjust(MIB)) as response:
            expect(f"{path} 1 MiB", response.status, status)
            response.read()

    for path in ("/mcp", "/mcpx", "/mcp/child", "/v1/entities/mcp/commands"):
        size = (4 if path == "/mcp" else 1) * MIB + 1
        # Leave the write side open and withhold every byte until the server responds.
        headers = {**JSON, "Content-Length": str(size)}
        with request("POST", path, headers, label=f"declared {size}") as response:
            expect(f"{path} early rejection of {size} bytes", response.status, 413)
