"""Exercise v0.46 HTTP and MCP contracts on a fresh public hearthd release."""

import argparse
from contextlib import closing
import hashlib
from http.client import HTTPConnection
import json
from pathlib import Path
import re
import signal
import socket
import tempfile

import lifecycle


# Canonical v0.46 captures. OpenAPI omits only last_heartbeat_at and
# lease_expires_at from AdapterRuntimeEvidenceBody.properties and .required.
OPENAPI = "ed148c521a51d296b4fb92ab85d15851b4e374f141bbb083ac1b6d996bbeff1c"
OPENAPI_30 = "b8eded22896f085df79d80cdf9a83b3767f8bcfbc4253f46fc164c92168e2f0f"
SCHEMAS = "1113c798956230b12178472a14eb47a708ad2b8e2befa35f0aa1877b59507b43"
CATALOG = "ef39a03ce7de48ced0e307e5ecaad33e9f35f3c4d499c24f18c3098d4b59f9c1"
SSE = "event: message\ndata: "
SCHEMA_NAMES = (
    "AdapterBody",
    "AdapterCollectionBody",
    "AdapterHealthBody",
    "AdapterHealthReasonBody",
    "AdapterHealthTransitionBody",
    "AdapterHealthTransitionCollectionBody",
    "AdapterRuntimeEvidenceBody",
    "AttemptBody",
    "AttemptCollectionBody",
    "AutomationBody",
    "AutomationCollectionBody",
    "AutomationDefinition",
    "AutomationHistoryCollectionBody",
    "AutomationHistoryEntryBody",
    "AutomationReplacement",
    "AutomationRunBody",
    "AvailabilityBody",
    "Band",
    "CanonicalHistoryMetrics",
    "CanonicalStateTree",
    "CommandBody",
    "CommandCollectionBody",
    "CommandRecordBody",
    "CommandResultBody",
    "ConversationAutomation",
    "ConversationBody",
    "ConversationSummaryBody",
    "CreateDashboardBody",
    "CreateLabelBody",
    "Dashboard",
    "Definition",
    "DefinitionContract",
    "DefinitionDiagnostic",
    "DefinitionSourceSpan",
    "DestinationBody",
    "DestinationCollectionBody",
    "DeviceAreaBody",
    "DeviceBody",
    "DeviceCollectionBody",
    "DeviceDetailBody",
    "DisplayHistoryMetrics",
    "DisplayStateTree",
    "EntityAreaBody",
    "EntityBody",
    "EntityCollectionBody",
    "EntityEventBody",
    "EntityEventCollectionBody",
    "EntityStateHistoryBody",
    "EntityStateHistoryCollectionBody",
    "ErrorDetail",
    "ErrorModel",
    "HealthReasonBody",
    "HealthTransitionBody",
    "HealthTransitionCollectionBody",
    "HistoryBody",
    "HistoryRangeBody",
    "HouseholdBody",
    "LabelBody",
    "LabelCollectionBody",
    "LabelRefBody",
    "ListConversationsBody",
    "ListOutputBody",
    "MessageBody",
    "MessageInput",
    "PairedEntityBody",
    "PairedStateBody",
    "PatchDeviceBody",
    "PatchEntityBody",
    "PatchLabelBody",
    "QuantityExtent",
    "QuantityMetadata",
    "QuestionAnswer",
    "SaveDashboardBody",
    "Scale",
    "SendBody",
    "StarterQuestionBody",
    "StarterQuestionsBody",
    "StateBody",
    "Summary",
    "ToolCall",
    "TurnBody",
    "TurnStateBody",
    "ViewContext",
)
REPRESENTATIVE_SCHEMAS = {
    "AdapterBody": "beef347641ac01ae36f9f8b277ace3ce92408d816dec78ba9c97d13f204b9ba8",
    "AdapterHealthBody": "6756e8d2611e37986314479b712bd9fdd00ce1ff794b47384556bb5220be339a",
    "AdapterRuntimeEvidenceBody": "93abbd9f43dde45f70ab9aea7bc89fcde5ee67c3484ae953859cb7b9278ac932",
    "AutomationDefinition": "d712c97294822fcb3ff07bd73c4c5dbe7ff1025d67281c5f9a6163373c010276",
    "CanonicalStateTree": "6bb0ebf3f4d27423b770527cd0cba17b57a256dbd22c2306ca66f556ad774724",
    "ErrorModel": "3dadfcb1084e4cb1d343fa195705b5f891c334ec32b68e436e5e49c23ceaf337",
}
SUFFIXLESS_SCHEMAS = (
    "AdapterBody",
    "AdapterHealthBody",
    "AdapterRuntimeEvidenceBody",
    "AutomationDefinition",
)
DOCS_CSP = (
    "default-src 'none'; base-uri 'none'; connect-src 'self'; form-action 'none'; "
    "frame-ancestors 'none'; sandbox allow-same-origin allow-scripts allow-popups "
    "allow-popups-to-escape-sandbox allow-downloads; script-src "
    "https://unpkg.com/@stoplight/elements@9.0.29/web-components.min.js; style-src "
    "'unsafe-inline' https://unpkg.com/@stoplight/elements@9.0.29/styles.min.css"
)
DOCS_STYLES = "https://unpkg.com/@stoplight/elements@9.0.29/styles.min.css"
DOCS_STYLES_SRI = "sha384-iVQBHadsD+eV0M5+ubRCEVXrXEBj+BqcuwjUwPoVJc0Pb1fmrhYSAhL+BFProHdV"
DOCS_SCRIPT = "https://unpkg.com/@stoplight/elements@9.0.29/web-components.min.js"
DOCS_SCRIPT_SRI = "sha384-enyjBaVmV00WFIo0D7AIVgtZ/4x0idVNWHotG8WUpvQo9HXgMSGAAW2YEOpiJTpP"


def canonical(value):
    return json.dumps(value, sort_keys=True, separators=(",", ":"), allow_nan=False)


def digest(value):
    return hashlib.sha256(canonical(value).encode()).hexdigest()


def expect(label, actual, expected):
    if canonical(actual) != canonical(expected):
        raise AssertionError(f"{label}: expected {expected!r}, got {repr(actual)[:300]}")


def tag_attributes(markup):
    attributes = {}
    for match in re.finditer(r'([A-Za-z_:][-A-Za-z0-9_:.]*)(?:\s*=\s*"([^"]*)")?', markup):
        attributes[match.group(1)] = match.group(2) or ""
    return attributes


MISSING_ROUTE_PATHS = (
    "/openapi/no-such-route",
    "/docs/missing",
    "/schemas",
    "/v1/no-such-route",
    "/mcp.json",
    "/api",
    "/openapi.bogus",
    "/arbitrary",
    "/no-such-route",
    "/a/b/c",
)


def check_spec_routes(fetch, *, exhaustive=True):
    """Check Huma schema, docs and OpenAPI asset routes and method handling."""
    responses = {}

    def get(path, media):
        if path not in responses:
            responses[path] = fetch("GET", path, 200, media)
        headers, body = responses[path]
        expect(f"GET {path} Allow", headers.get("Allow"), None)
        return headers, body

    def unmatched_methods(path, *, head_status=405, head_media=None):
        headers, body = fetch("OPTIONS", path, 204, None)
        expect(f"OPTIONS {path} Allow", headers.get("Allow"), "OPTIONS, GET")
        expect(f"OPTIONS {path} body", body, "")
        headers, body = fetch("POST", path, 405, "application/json")
        expect(f"POST {path} Allow", headers.get("Allow"), "OPTIONS, GET")
        expect(f"POST {path} body", json.loads(body), {"message": "Method Not Allowed"})
        headers, body = fetch("HEAD", path, head_status, head_media)
        if head_status == 405:
            expect(f"HEAD {path} Allow", headers.get("Allow"), "OPTIONS, GET")
        expect(f"HEAD {path} body", body, "")

    headers, body = fetch("GET", "/schemas", 404, "application/json")
    expect("/schemas Allow", headers.get("Allow"), None)
    expect("/schemas", json.loads(body), {"message": "Not Found"})
    for method in ("OPTIONS", "POST"):
        headers, body = fetch(method, "/schemas", 404, "application/json")
        expect(f"{method} /schemas Allow", headers.get("Allow"), None)
        expect(f"{method} /schemas", json.loads(body), {"message": "Not Found"})
    headers, body = fetch("HEAD", "/schemas", 404, None)
    expect("HEAD /schemas Allow", headers.get("Allow"), None)
    expect("HEAD /schemas body", body, "")

    for path in MISSING_ROUTE_PATHS:
        for method, media, body in (
            ("GET", "application/json", '{"message":"Not Found"}\n'),
            ("OPTIONS", "application/json", '{"message":"Not Found"}\n'),
            ("POST", "application/json", '{"message":"Not Found"}\n'),
            ("HEAD", None, ""),
        ):
            headers, actual = fetch(method, path, 404, media)
            expect(f"{method} {path} Allow", headers.get("Allow"), None)
            expect(f"{method} {path}", actual, body)

    for path in ("/schemas/missing", "/schemas/missing.json", "/schemas/Name/extra"):
        headers, body = get(path, "application/json")
        expect(f"{path} body", json.loads(body), None)
        unmatched_methods(path)

    for path in ("/schemas/AutomationDefinition", "/schemas/AutomationDefinition.json"):
        headers, body = get(path, "application/json")
        expect(f"{path} SHA-256", digest(json.loads(body)),
               REPRESENTATIVE_SCHEMAS["AutomationDefinition"])
        unmatched_methods(path)

    names = SCHEMA_NAMES if exhaustive else tuple(REPRESENTATIVE_SCHEMAS)
    schemas = {}
    bodies = {}
    for name in names:
        path = f"/schemas/{name}.json"
        headers, body = get(path, "application/json")
        value = json.loads(body)
        if not isinstance(value, dict):
            raise AssertionError(f"{path}: expected a JSON schema object")
        schemas[name] = value
        bodies[path] = body
    if exhaustive:
        expect("schema count", len(schemas), 83)
        expect("schemas SHA-256", digest(schemas), SCHEMAS)
    else:
        for name, expected in REPRESENTATIVE_SCHEMAS.items():
            expect(f"{name} SHA-256", digest(schemas[name]), expected)

    runtime = schemas["AdapterRuntimeEvidenceBody"]["properties"]
    required = schemas["AdapterRuntimeEvidenceBody"].get("required", [])
    for field in ("last_heartbeat_at", "lease_expires_at"):
        if field in runtime or field in required:
            raise AssertionError(f"schema endpoint still exposes {field}")

    expect("AdapterBody health ref", schemas["AdapterBody"]["properties"]["health"]["$ref"],
           "/schemas/AdapterHealthBody.json")
    expect("AdapterHealthBody reason ref", schemas["AdapterHealthBody"]["properties"]["reason"]["$ref"],
           "/schemas/AdapterHealthReasonBody.json")
    expect("AdapterHealthBody runtime ref", schemas["AdapterHealthBody"]["properties"]["runtime"]["$ref"],
           "/schemas/AdapterRuntimeEvidenceBody.json")
    expect("ErrorModel errors ref",
           schemas["ErrorModel"]["properties"]["errors"]["items"]["$ref"],
           "/schemas/ErrorDetail.json")
    expect("CanonicalStateTree recursive ref",
           schemas["CanonicalStateTree"]["anyOf"][1]["additionalProperties"]["$ref"],
           "/schemas/CanonicalStateTree.json")
    expect("AutomationDefinition internal ref",
           schemas["AutomationDefinition"]["properties"]["conditions"]["$ref"], "#/$defs/condition")

    for name in SUFFIXLESS_SCHEMAS:
        path = f"/schemas/{name}"
        _, body = get(path, "application/json")
        expect(f"{path} representation", body, bodies[f"/schemas/{name}.json"])
        if path != "/schemas/AutomationDefinition":
            unmatched_methods(path)

    headers, body = get("/docs", "text/html")
    expect("/docs Content-Security-Policy", headers.get("Content-Security-Policy"), DOCS_CSP)
    link = re.search(r"<link\b[^>]*>", body)
    script = re.search(r"<script\b[^>]*>", body)
    element = re.search(r"<elements-api\b[^>]*>", body, re.DOTALL)
    if not link or not script or not element:
        raise AssertionError("/docs: missing stylesheet, script or elements-api")
    link_attrs = tag_attributes(link.group())
    expect("/docs stylesheet rel", link_attrs.get("rel"), "stylesheet")
    expect("/docs stylesheet href", link_attrs.get("href"), DOCS_STYLES)
    expect("/docs stylesheet integrity", link_attrs.get("integrity"), DOCS_STYLES_SRI)
    expect("/docs stylesheet crossorigin", link_attrs.get("crossorigin"), "")
    script_attrs = tag_attributes(script.group())
    expect("/docs script src", script_attrs.get("src"), DOCS_SCRIPT)
    expect("/docs script integrity", script_attrs.get("integrity"), DOCS_SCRIPT_SRI)
    expect("/docs script crossorigin", script_attrs.get("crossorigin"), "")
    element_attrs = tag_attributes(element.group())
    expect("/docs apiDescriptionUrl", element_attrs.get("apiDescriptionUrl"), "/openapi.yaml")
    expect("/docs router", element_attrs.get("router"), "hash")
    expect("/docs layout", element_attrs.get("layout"), "sidebar")
    unmatched_methods("/docs")

    headers, body = get("/openapi.json", "application/openapi+json")
    expect("/openapi.json SHA-256", digest(json.loads(body)), OPENAPI)
    unmatched_methods("/openapi.json", head_status=200,
                      head_media="application/openapi+json")

    headers, body = get("/openapi-3.0.json", "application/openapi+json")
    expect("/openapi-3.0.json SHA-256", digest(json.loads(body)), OPENAPI_30)
    unmatched_methods("/openapi-3.0.json")

    for path, expected in (("/openapi.yaml", OPENAPI), ("/openapi-3.0.yaml", OPENAPI_30)):
        headers, body = get(path, "application/openapi+yaml")
        try:
            document = json.loads(body)
        except ValueError as error:
            raise AssertionError(f"{path}: expected YAML 1.2 JSON flow syntax ({error})") from None
        expect(f"{path} SHA-256", digest(document), expected)
        unmatched_methods(path)


def check_http(fetch, port, *, include_agent=True, exhaustive=False):
    _, body = fetch("GET", "/openapi.json", 200, "application/openapi+json")
    spec = json.loads(body)
    expect("OpenAPI SHA-256", digest(spec), OPENAPI)
    paths = spec["paths"]
    operations = [op["operationId"] for methods in paths.values() for op in methods.values()]
    expect("distinct operations", len(set(operations)), 54)
    empty = {
        "get-household": {"timezone": "UTC", "unit_system": "metric"},
        "list-agent-conversations": {"conversations": []},
        "list-agent-starter-questions": {"starter_questions": [], "enabled": False,
                                         "generated_at": None},
        "list-notifications": {"items": [], "next_cursor": None},
        "list-notification-destinations": {"items": [], "next_cursor": None},
    }
    # Probe method selection before body decoding, ID validation or side effects.
    for template, methods in paths.items():
        if not include_agent and template.startswith("/v1/agent/"):
            continue
        path = re.sub(r"\{[^}]+\}", "missing", template)
        # Echo advertises OPTIONS first, then registered methods in lexical order.
        allow = ", ".join(["OPTIONS", *sorted(m.upper() for m in methods)])
        headers, body = fetch("OPTIONS", path, 204, None)
        expect(f"{path} OPTIONS", body, "")
        expect(f"{path} Allow", headers.get("Allow"), allow)
        if "get" in methods and path == template:
            headers, body = fetch("GET", path, 200, "application/json")
            operation = methods["get"]
            expected = empty.get(operation["operationId"], {"items": []})
            response = operation["responses"]["200"]["content"]["application/json"]
            name = response["schema"]["$ref"].split("/")[-1]
            schema = spec["components"]["schemas"][name]
            link = None
            # Huma adds both links to reflected objects, excluding custom schemas.
            if "$schema" in schema.get("properties", {}):
                resource = f"/schemas/{name}.json"
                expected["$schema"] = f"http://127.0.0.1:{port}{resource}"
                link = f'<{resource}>; rel="describedBy"'
            expect(f"{path} Link", headers.get("Link"), link)
            expect(path, json.loads(body), expected)

    headers, body = fetch("POST", "/v1/household", 405, "application/json")
    expect("wrong method", json.loads(body), {"message": "Method Not Allowed"})
    expect("household Allow", headers.get("Allow"), "OPTIONS, GET")
    for path in ("/v1/missing", "/v1/Devices", "/v1/entities/missing/unknown"):
        headers, body = fetch("GET", path, 404, "application/json")
        expect(path, json.loads(body), {"message": "Not Found"})
        expect(f"{path} Allow", headers.get("Allow"), None)
    check_spec_routes(fetch, exhaustive=exhaustive)
    check_automation_revisions(fetch, port)


def check_automation_revisions(fetch, port):
    fixture = Path(__file__).resolve().parents[2] / "contracts/automations/v1/revisions.json"
    revisions = json.loads(fixture.read_text())
    definition = revisions["definition"]
    problems = revisions["problems"]

    def expected_problem(name):
        problem = problems[name]
        if "$schema" not in problem:
            return problem
        return {**problem, "$schema": f"http://127.0.0.1:{port}{problem['$schema']}"}

    def expected_link(name):
        path = problems[name].get("$schema")
        return None if path is None else f'<{path}>; rel="describedBy"'

    headers, body = fetch("POST", "/v1/automations", 201, "application/json",
                          {"Content-Type": "application/json"}, json.dumps(definition))
    created = json.loads(body)
    expect("created Automation fields", sorted(created),
           ["created_at", "definition", "id", "revision", "updated_at"])
    if (not isinstance(created.get("id"), str)
            or not created["id"].startswith("aut_")
            or not isinstance(created.get("created_at"), str)
            or not isinstance(created.get("updated_at"), str)):
        raise AssertionError("created Automation: invalid identity or timestamps")
    expect("created Automation", created, {
        "id": created.get("id"),
        "revision": 1,
        "created_at": created.get("created_at"),
        "updated_at": created.get("updated_at"),
        "definition": definition,
    })
    expect("created Automation Location", headers.get("Location"),
           f"/v1/automations/{created['id']}")
    expect("created Automation Link", headers.get("Link"), None)
    path = f"/v1/automations/{created['id']}"
    current = created

    steps = revisions["steps"]
    expect("Automation revision step count", len(steps), 16)
    for index, step in enumerate(steps, 1):
        label = f"revision step {index} {step['method']}"
        if step["method"] == "PUT":
            payload = {"definition": {**definition, "name": step["name"]}}
            if "expected_revision" in step:
                payload["expected_revision"] = step["expected_revision"]
            media = "application/json" if step["status"] == 200 else "application/problem+json"
            headers, body = fetch("PUT", path, step["status"], media,
                                  {"Content-Type": "application/json"},
                                  json.dumps(payload), label)
        else:
            query = (f"?expected_revision={step['expected_revision']}"
                     if "expected_revision" in step else "")
            media = {"204": None, "409": "application/problem+json",
                     "422": "application/problem+json"}[str(step["status"])]
            headers, body = fetch("DELETE", path + query, step["status"], media,
                                  label=label)
        if step["status"] == 204:
            expect(f"{label} body", body, "")
            expect(f"{label} Link", headers.get("Link"), None)
            read_status, read_media = 404, "application/problem+json"
        elif step["status"] == 200:
            saved = json.loads(body)
            expect(f"{label} fields", sorted(saved),
                   ["created_at", "definition", "id", "revision", "updated_at"])
            expect(f"{label} identity", [saved.get("id"), saved.get("created_at")],
                   [current["id"], current["created_at"]])
            expect(f"{label} saved definition",
                   [saved.get("revision"), saved.get("definition")],
                   [step["revision"], {**definition, "name": step["name"]}])
            if not isinstance(saved.get("updated_at"), str):
                raise AssertionError(f"{label}: updated_at is not a string")
            expect(f"{label} Link", headers.get("Link"), None)
            current = saved
            read_status, read_media = 200, "application/json"
        else:
            expect(f"{label} problem", json.loads(body),
                   expected_problem(step["problem"]))
            expect(f"{label} Link", headers.get("Link"),
                   expected_link(step["problem"]))
            read_status, read_media = 200, "application/json"
        read_headers, read_body = fetch("GET", path, read_status, read_media,
                                        label=f"{label} read-back")
        if read_status == 404:
            expect(f"{label} absence", json.loads(read_body),
                   expected_problem("notFound"))
            expect(f"{label} absence Link", read_headers.get("Link"), None)
        else:
            expect(f"{label} persisted state", json.loads(read_body), current)
            expect(f"{label} read-back Link", read_headers.get("Link"), None)

    malformed = '{"name":"synthetic-private-automation"'
    headers, body = fetch("POST", "/v1/automations", 422, "application/problem+json",
                          {"Content-Type": "application/json"}, malformed,
                          "malformed Automation")
    expect("malformed Automation problem", json.loads(body), {
        "$schema": f"http://127.0.0.1:{port}/schemas/ErrorModel.json",
        "title": "Unprocessable Entity",
        "status": 422,
        "detail": "validation failed",
        "errors": [{"message": "unexpected end of JSON input", "location": "body"}],
    })
    expect("malformed Automation Link", headers.get("Link"),
           '</schemas/ErrorModel.json>; rel="describedBy"')
    if "synthetic-private-automation" in body:
        raise AssertionError("malformed Automation echoed its request body")
    headers, body = fetch("GET", "/v1/automations", 200, "application/json")
    expect("malformed Automation persisted absence", json.loads(body), {"items": []})
    expect("malformed Automation list Link", headers.get("Link"), None)


def check_mcp(fetch):
    # Sanitized protocol capture; directList retains the envelope only.
    cases = json.loads(Path(__file__).with_name("protocol_cases.json").read_text())
    expect("MCP captures", len(cases), 16)
    for case in cases:
        label = case["case"]
        expected = case["responseHeaders"]
        media = expected.get("Content-Type")
        headers, body = fetch(case["method"], "/mcp", case["status"], media,
                              case["headers"], case["body"], label)
        for name in set(expected) | {"Allow", "Cache-Control", "X-Accel-Buffering",
                                     "X-Content-Type-Options", "Mcp-Session-Id"}:
            expect(f"{label} {name}", headers.get(name), expected.get(name))
        if media == "text/event-stream":
            if not body.startswith(SSE) or not body.endswith("\n\n") or body.count("\n") != 3:
                raise AssertionError(f"{label}: expected one complete SSE message")
            body = json.loads(body[len(SSE):-2])
            if label == "directList":
                expect("MCP catalog SHA-256", digest(body["result"].pop("tools")), CATALOG)
        elif media == "application/json":
            body = json.loads(body)
        expect(label, body, case["responseBody"])

    plain = "text/plain; charset=utf-8"
    _, body = fetch("GET", "/mcp", 403, plain,
                    {"Host": "foreign.example", "X-Forwarded-Host": "localhost"})
    expect("foreign Host", body, 'Forbidden: invalid Host header "foreign.example"\n')
    _, body = fetch("POST", "/mcp", 400, plain,
                    {"Host": "LOCALHOST", "Content-Type": "application/json",
                     "Accept": "application/json, text/event-stream"},
                    '{"jsonrpc":"2.0","id":3,"method":"Ping"}')
    expect("case-sensitive method", body, 'JSON RPC not handled: "Ping" unsupported\n')


def client(port, deadline):
    def fetch(method, path, status, media, headers=None, data=None, label=""):
        context = f"{method} {path} {label}".strip()
        with closing(HTTPConnection("127.0.0.1", port, timeout=lifecycle.remaining(deadline))) as conn:
            conn.request(method, path, data, headers or {})
            with conn.getresponse() as response:
                expect(context, response.status, status)
                expect(f"{context} Content-Type", response.getheader("Content-Type"), media)
                return response.headers, response.read().decode()

    return fetch


def verify_http(port, deadline):
    check_http(client(port, deadline), port, include_agent=False)


def verify_automation_revisions(port, deadline):
    check_automation_revisions(client(port, deadline), port)


def verify_mcp(port, deadline):
    check_mcp(client(port, deadline))


def verify(port, deadline):
    from stream_contract import check_stream

    check_stream(client(port, deadline), "127.0.0.1", port, deadline)
    check_http(client(port, deadline), port)
    verify_mcp(port, deadline)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    probes = {"all": verify, "non-agent-http": verify_http, "mcp": verify_mcp,
              "automation-revisions": verify_automation_revisions}
    parser.add_argument("--only", choices=probes, default="all")
    args = parser.parse_args()
    with tempfile.TemporaryDirectory(prefix="hearth-contracts-") as directory:
        root = Path(directory).resolve()
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            port = sock.getsockname()[1]
        config = root / "hearthd.yaml"
        config.write_text(
            f"http_addr: 127.0.0.1:{port}\n"
            f"sqlite_path: {root / 'hearthd.db'}\n"
            "household_timezone: UTC\n"
            "adapters: []\n"
            "agent:\n"
            "  base_url: https://127.0.0.1:1\n"
            "  starter_questions: {enabled: false}\n"
        )
        lifecycle.run("public contracts", args.binary.resolve(strict=True), config, "--create",
                      port=port, stop=signal.SIGTERM, simulator=probes[args.only])


if __name__ == "__main__":
    main()
