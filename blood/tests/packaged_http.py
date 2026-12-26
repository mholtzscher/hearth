"""Verify a freshly started, ready hearthd release on numeric HTTP loopback."""

import argparse
from contextlib import closing, contextmanager
from http.client import HTTPConnection
from ipaddress import ip_address
import json
import time
from urllib.parse import urlsplit

from lifecycle import FACTS, GAP, remaining
from public_contracts import OPENAPI, check_mcp, check_spec_routes, digest, expect
from public_limits import check_limits
from stream_contract import check_stream


JSON_TYPES = ("application/json", "application/problem+json")
BACKEND_ONLY = ("/", "/index.html", "/devices/abc", "/assets/test.bin")
PRIVATE = ("/mcp.json", "/agent/system_prompt.md", "/agent/compose_view.schema.json")


def endpoint(value):
    url = urlsplit(value if "://" in value else "//" + value)
    if (url.scheme not in ("", "http") or url.username is not None
            or url.path not in ("", "/") or url.query or url.fragment
            or not url.port or not url.hostname or "%" in url.hostname
            or not ip_address(url.hostname).is_loopback):
        raise argparse.ArgumentTypeError("expected numeric loopback HOST:PORT")
    return url.hostname, url.port


def verify(host, port):
    deadline = time.monotonic() + 15

    @contextmanager
    def request(method, path, headers=None, data=None, label=""):
        context = f"{method} {path} {label}".strip()
        try:
            with closing(HTTPConnection(host, port, timeout=min(4, remaining(deadline)))) as conn:
                conn.request(method, path, data, headers or {})
                with conn.getresponse() as response:
                    yield response
        except OSError as error:
            raise AssertionError(f"{context}: {error}") from error

    def fetch(method, path, status, media, headers=None, data=None, label=""):
        with request(method, path, headers, data, label) as response:
            context = f"{method} {path} {label}".strip()
            expect(context, response.status, status)
            expect(f"{context} Content-Type", response.getheader("Content-Type"), media)
            return response.headers, response.read().decode()

    def health(path, status):
        _, body = fetch("GET", path, 200, "application/json")
        expect(path, json.loads(body), {"status": status})

    def missing(path):
        with request("GET", path) as response:
            expect(path, response.status, 404)
            media = response.getheader("Content-Type")
            if media not in JSON_TYPES:
                raise AssertionError(f"{path}: expected a JSON 404, got {media}")
            body = response.read().decode()
        try:
            value = json.loads(body)
        except ValueError:
            raise AssertionError(f"{path}: expected JSON in 404 body") from None
        if not isinstance(value, dict):
            raise AssertionError(f"{path}: expected a JSON object in 404 body")

    health("/healthz", "ok")
    health("/readyz", "ready")
    for path in (*BACKEND_ONLY, *PRIVATE):
        missing(path)
    _, spec = fetch("GET", "/openapi.json", 200, "application/openapi+json")
    expect("OpenAPI SHA-256", digest(json.loads(spec)), OPENAPI)
    _, head = fetch("HEAD", "/openapi.json", 200, "application/openapi+json")
    expect("HEAD /openapi.json body", head, "")
    # Representative schemas and the full Huma route matrix keep packaged checks within 15s.
    check_spec_routes(fetch, exhaustive=False)

    # Includes the pinned 41-tool catalog, initialize negotiation, Host and method errors.
    check_mcp(fetch)
    check_stream(fetch, host, port, deadline)
    check_limits(request, fetch)
    for headers in ({}, {"Last-Event-ID": "1"}):
        with request("GET", FACTS, headers) as stream:
            expect(FACTS, stream.status, 200)
            expect(FACTS, stream.getheader("Content-Type"), "text/event-stream")
            expect(FACTS, stream.getheader("Cache-Control"), "no-store")
            expect("chunked stream", stream.chunked, True)
            if stream.read(len(GAP)) != GAP:
                raise AssertionError(f"{headers}: expected connected gap before any facts")
            health("/readyz", "ready")
    remaining(deadline)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("endpoint", type=endpoint, metavar="HOST:PORT")
    verify(*parser.parse_args().endpoint)
    print("Packaged HTTP, OpenAPI, MCP, body limits and live SSE passed")
