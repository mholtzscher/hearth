"""Check explicit Dashboard saves and revision guards on the public release."""

import json

import lifecycle
from public_contracts import client, expect
from tool_roundtrip import run_simulator


ROOT = "/v1/dashboards"
ERRORS = {400: "invalid dashboard input", 404: "dashboard not found",
          409: "dashboard revision conflict"}


def draft(entity, title):
    source = {"kind": "entity-state", "entity_id": entity, "entity_type": "hearth.power/v1"}
    tile = {"type": "ToggleTile", "props": {"source": source}}
    return {"schema_version": 1, "catalog_version": "hearth.dashboard/v1", "title": title,
            "spec": {"root": "switch", "elements": {"switch": tile}}}


def verify(port, deadline):
    fetch = client(port, deadline)

    def api(method, path, status=200, **payload):
        media = "application/problem+json" if status in ERRORS else "application/json"
        _, body = fetch(method, path, status, None if status == 204 else media,
                        {"Content-Type": "application/json"} if payload else {},
                        json.dumps(payload) if payload else None)
        if status == 204:
            expect("empty delete", body, "")
            return
        result = json.loads(body)
        if status in ERRORS:
            expect(path, [result["status"], result["detail"]], [status, ERRORS[status]])
        return result

    power, cover = lifecycle.simulator_ready(port, deadline)
    initial = draft(power["id"], "Bench")
    # Keep the schema valid but bind the power control to an actual cover.
    unsupported = draft(cover["id"], "Wrong target")
    api("POST", ROOT, 400, definition=unsupported)
    expect("no implicit create", api("GET", ROOT)["items"], [])
    created = api("POST", ROOT, 201, definition=initial)
    path = f"{ROOT}/{created['id']}"
    expect("created", [created["revision"], created["definition"]], [1, initial])
    expect("read created", api("GET", path), created)

    revised = dict(initial, title="Workshop")
    api("PUT", path, 400, expected_revision=1, definition=unsupported)
    expect("draft remains local", api("GET", path), created)
    saved = api("PUT", path, expected_revision=1, definition=revised)
    expect("saved", [saved["id"], saved["revision"], saved["definition"], saved["created_at"]],
           [created["id"], 2, revised, created["created_at"]])
    api("PUT", path, 409, expected_revision=1, definition=initial)
    api("DELETE", path + "?expected_revision=1", 409)
    expect("stale writes preserved save", api("GET", path), saved)
    summary, = api("GET", ROOT)["items"]
    expected = {k: saved[k] for k in ("id", "revision", "created_at", "updated_at")}
    expect("library", summary, dict(expected, title=revised["title"]))
    api("DELETE", path + "?expected_revision=2", 204)
    api("GET", path, 404)
    expect("empty library", api("GET", ROOT)["items"], [])


if __name__ == "__main__":
    run_simulator(__doc__, verify)
