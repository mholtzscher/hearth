"""Assertions for the shipped five scripted profiles, using public HTTP and MCP."""

from concurrent.futures import ThreadPoolExecutor
import json
from uuid import UUID


HEALTHY = "sim-healthy"
FUNCTIONS = f"adapters/{HEALTHY}/functions"
CAPTURES = "sim/notifications/requests"
PENDING = "sim/functions/invocations"


def require(ok, message):
    if not ok:
        raise AssertionError(message)


def identity(value, prefix):
    kind, raw = value.split("_", 1)
    parsed = UUID(raw)
    require(kind == prefix and str(parsed) == raw and parsed.version == 7, value)
    return value


def fields(row, **expected):
    for key, value in expected.items():
        require(row[key] == value and type(row[key]) is type(value),
                f"{key}: expected {value!r}, got {row[key]!r}")


def inventory(api, waiting):
    # Registration and initial Observations may follow process readiness.
    while True:
        entities = api.items("entities", units="canonical")
        if len(entities) < 122:
            waiting[0] = f"Core Entities {len(entities)}/122"
            continue
        public = {identity(e["id"], "ent"): e for e in entities}
        require(len(public) == len(entities) == 122, "unexpected Entity inventory")
        controls = api("sim/entities")
        if len(controls) < len(public):
            waiting[0] = f"simulator controls {len(controls)}/122"
            continue
        index = {}
        for row in controls:
            item = public[row["entity_id"]]
            fields(item, adapter_id=row["adapter_id"], type=row["entity_type"], enabled=True)
            index[row["adapter_id"], row["binding_key"], row["key"]] = item
        require(len(index) == len(controls) == len(public)
                and {r["entity_id"] for r in controls} == public.keys(), "control inventory")
        require({k[0] for k in index} == {
            HEALTHY, "sim-unhealthy", "sim-rejecting", "sim-timeout", "sim-unavailable"
        }, "missing profile")
        missing = []
        for (adapter, binding, key), item in index.items():
            label = f"{adapter}/{binding}/{key}"
            availability = item["availability"]
            if adapter == "sim-unavailable":
                require(item["state"] is None, f"{label}: unavailable Entity has initial State")
                if availability["status"] != "unavailable":
                    missing.append(label + " unavailable")
                else:
                    fields(availability["reason"], code="adapter.simulated-unavailable-light.measurement_stale")
            elif item["type"] in ("hearth.enumevent/v1", "hearth.enumaction/v1"):
                require(item["state"] is None, f"{label}: {item['type']} has unexpected State")
            else:
                if not item["state"]:
                    missing.append(label + " initial State")
                if key == "power" and availability["status"] != "available":
                    missing.append(label + " available")
        if not missing:
            break
        waiting[0] = ", ".join(missing[:5])
    waiting[0] = "Adapter health"
    while True:
        adapters = api.items("adapters")
        health = {a["id"]: a["health"]["status"] for a in adapters}
        if health == {k[0]: "unhealthy" if k[0] == "sim-unhealthy" else "healthy" for k in index}:
            break
        waiting[0] = f"expected five Adapter health reports with only sim-unhealthy unhealthy; got {health}"
    waiting[0] = "Device inventory"
    devices = api.items("devices")
    require(len(devices) == 33 and {identity(d["id"], "dev") for d in devices}
            == {e["device_id"] for e in entities}, "Device inventory")
    return index


# Scripted fixture expectations keyed independently of Core's generated IDs.
DEVICES = {
    "sim-healthy": {
        "hallway-thermostat": ("Hallway thermostat", "thermostat"),
        "simulated-garage-door": ("Simulated garage door", "cover"),
        "simulated-air-purifier": ("Simulated air purifier", "air-purifier"),
        "simulated-light": ("Simulated light", "light"),
        "simulated-climate": ("Simulated climate", "sensor"),
        "simulated-plug": ("Simulated plug", "relay"),
        "simulated-button": ("Simulated button", "sensor"),
        "simulated-forecast": ("Simulated forecast", "sensor"),
        "simulated-allergy-outlook": ("Simulated allergy outlook", "sensor"),
        "living-room-sensor": ("Living room sensor", "sensor"),
        "kitchen-sensor": ("Kitchen sensor", "sensor"),
        "office-sensor": ("Office sensor", "sensor"),
        "bedroom-sensor": ("Bedroom sensor", "sensor"),
        "nursery-sensor": ("Nursery sensor", "sensor"),
        "garage-sensor": ("Garage sensor", "sensor"),
        "outdoor-sensor": ("Outdoor sensor", "sensor"),
        "freezer-sensor": ("Freezer sensor", "sensor"),
        "kitchen-metered-plug": ("Kitchen metered plug", "relay"),
        "office-metered-plug": ("Office metered plug", "relay"),
        "air-quality-monitor": ("Entrée air quality monitor beside the downstairs hallway entrance", "sensor"),
        "weather-station": ("Weather station", "sensor"),
        "hallway-light": ("Hallway light", "light"),
        "bedside-light": ("Bedside light", "light"),
        "kitchen-white-light": ("Kitchen tunable white light", "light"),
        "living-room-color-light": ("Living room color light", "light"),
        "diagnostic-patterns": ("Dashboard diagnostic patterns", "sensor"),
        "diagnostic-ranges": ("Dashboard diagnostic ranges", "sensor"),
    },
    "sim-unhealthy": {
        "simulated-unhealthy-sensor": ("Simulated unhealthy sensor", "sensor"),
    },
    "sim-rejecting": {
        "simulated-rejecting-plug": ("Simulated rejecting plug", "relay"),
        "simulated-rejecting-light": ("Simulated rejecting light", "light"),
    },
    "sim-timeout": {
        "simulated-timeout-plug": ("Simulated timeout plug", "relay"),
        "simulated-timeout-light": ("Simulated timeout light", "light"),
    },
    "sim-unavailable": {
        "simulated-unavailable-light": ("Simulated unavailable light", "light"),
    },
}


def device_details(api, call, index):
    ids = {}
    for (adapter, binding, _), entity in index.items():
        device = entity["device_id"]
        require(ids.setdefault((adapter, binding), device) == device,
                f"{adapter}/{binding}: split Device")
    require(len(set(ids.values())) == len(ids) == 33, "expected 33 distinct Devices")
    errors = []
    for adapter, bindings in DEVICES.items():
        for binding, (name, kind) in bindings.items():
            device = ids[adapter, binding]
            http = api(f"devices/{device}")
            mcp = call("get_device", device_id=device)
            fields(http, id=device, name=name)
            fields(mcp, device_id=device, name=name)
            if http["kind"] != kind or mcp["kind"] != kind:
                errors.append(f"{adapter}/{binding}: expected {kind}, "
                              f"HTTP={http['kind']}, MCP={mcp['kind']}")
    require(not errors, "Device kind mismatch:\n" + "\n".join(errors))


def fact(stream, entity, report, after, forbidden=None, **body):
    while True:
        line = stream.readline()
        if line.startswith(b":") or line == b"\n":
            continue
        require(line == b"event: fact\n", f"unexpected SSE frame: {line!r}")
        data = stream.readline()
        require(data.startswith(b"data: ") and stream.readline() == b"\n", "incomplete Fact")
        row = json.loads(data[6:])
        require(row["sequence"] > after, "replayed Fact")
        after = row["sequence"]
        if forbidden is not None:
            require(row["entity_id"] != forbidden, "stateless action emitted a live Fact")
        if row["entity_id"] == entity:
            fields(row, report_id=report)
            fields(row["body"], **body)
            return after


def history(api, path, key, report, **params):
    while True:
        matches = [r for r in api.items(path, **params) if r[key] == report]
        if matches:
            row, = matches
            return row


def worker(api, entity):
    row, = [r for r in api("sim/entities") if r["entity_id"] == entity]
    return row


def action_publish(api, action):
    path = f"entities/{action}"
    command(api, action, "trigger", {"name": "blink"}, "dispatched")
    fields(api(path), state=None)
    row = api(f"sim/{path}/publish", "POST", {})
    fields(row, adapter_id=HEALTHY, entity_id=action, event_source=False, current={})
    require("event_id" not in row, "action returned an Event ID")
    report = identity(row["observation_id"], "obs")
    rejected = history(api, path + "/state/history", "observation_id", report,
                       disposition="rejected")
    fields(rejected, disposition="rejected", rejection_code="invalid_value")
    require("value" not in rejected, "rejected action exposed a value")
    fields(api(path), state=None)


def unavailable_publish(api, temperature):
    path = f"entities/{temperature}"
    fields(api(path), state=None)
    fields(worker(api, temperature), current=35000)
    row = api(f"sim/{path}/publish", "POST", {})
    fields(row, adapter_id="sim-unavailable", entity_id=temperature, current=35000)
    require("event_id" not in row, "temperature returned an Event ID")
    report = identity(row["observation_id"], "obs")
    evidence = history(api, path + "/state/history", "observation_id", report)
    fields(evidence, disposition="applied", value=35000)
    entity = api(path)
    fields(entity["state"], observation_id=report, canonical={"value": 35000, "unit": "mCel"})
    fields(entity["availability"], status="unavailable")
    return report


def explicit_null(api, power):
    error = api(f"sim/entities/{power}/publish", "POST", {"value": None}, 400)
    require(set(error) == {"error"} and isinstance(error["error"], str) and error["error"],
            "expected a simulator error without publication IDs")


def publications(api, power, button):
    path = f"sim/entities/{power}"
    for action, paused in (("pause", True), ("resume", False)):
        fields(api(path + "/" + action, "POST"), entity_id=power, paused=paused)
        listed, = [r for r in api("sim/entities") if r["entity_id"] == power]
        fields(listed, paused=paused)

    def publish(value):
        row = api(path + "/publish", "POST", {"value": value})
        fields(row, entity_id=power, current=value)
        require("event_id" not in row, "Observation returned an Event ID")
        report = identity(row["observation_id"], "obs")
        while True:
            state = api(f"entities/{power}")["state"]
            if state["observation_id"] == report:
                fields(state, canonical=value)
                return report

    with api.facts() as stream:
        first = publish(False)
        sequence = fact(stream, power, first, 0, kind="reading", value=False, disposition="applied")
    missed = publish(True)
    # Silence the periodic button before joining; only the explicit press may arrive.
    fields(api(f"sim/entities/{button}/pause", "POST"), paused=True)
    with api.facts(sequence) as stream:
        live = publish(False)
        require(len({first, missed, live}) == 3, "reused Observation ID")
        # The first power Fact must be live, even with Last-Event-ID supplied.
        sequence = fact(stream, power, live, sequence, kind="reading", value=False, disposition="applied")
        row = api(f"sim/entities/{button}/publish", "POST", {"name": "single_press"})
        require("observation_id" not in row, "Event returned an Observation ID")
        event = identity(row["event_id"], "evt")
        fact(stream, button, event, sequence, kind="event", name="single_press")
        accepted = history(api, f"entities/{button}/events", "event_id", event)
        fields(accepted, entity_id=button, disposition="accepted", name="single_press")
        fields(api(f"entities/{button}"), state=None)
        fields(row, adapter_id=HEALTHY, entity_id=button, event_source=True,
               paused=True, current="single_press")
        fields(worker(api, button), paused=True, current="single_press")
    fields(api(f"sim/entities/{button}/resume", "POST"), paused=False)


def command(api, entity, operation, params, outcome, status=200, detail=None, code=None):
    body = dict(operation=operation, parameters=params)
    path = f"entities/{entity}/commands"
    reply = api(path, "POST", body, status)
    record, = api.items(path)
    command_id = identity(record["id"], "cmd")
    require(api("commands/" + command_id) == record, "Command detail differs from history")
    fields(record, entity_id=entity, status=outcome, **body)
    require(record["completed_at"] and record.get("failure_code") == code, outcome)
    if detail:
        fields(reply, status=status, detail=detail)
    else:
        fields(reply, command_id=command_id, status=outcome)
    if outcome == "satisfied":
        obs = identity(reply["observation_id"], "obs")
        fields(record, outcome_observation_id=obs)
        fields(reply, value=params["value"])
        while True:
            current = api(f"entities/{entity}")
            if current["availability"]["status"] == "available":
                require(not current["availability"].get("reason"), "available with stale reason")
                fields(current["state"], observation_id=obs, canonical=params["value"])
                evidence, = [r for r in api.items(f"entities/{entity}/state/history")
                             if r["observation_id"] == obs]
                fields(evidence, disposition="applied", value=params["value"])
                break
    else:
        require(not record.get("outcome_observation_id"), outcome)
        if outcome == "dispatched":
            require(reply == dict(command_id=command_id, status=outcome), outcome)
        require(bool(record.get("accepted_at")) == (outcome != "rejected"), outcome)


def captures(api):
    rows, after = [], 0
    while True:
        page = api(f"{CAPTURES}?adapter_id={HEALTHY}&limit=1&after_sequence={after}")
        meta, = page["metadata"]
        fields(meta, adapter_id=HEALTHY, dropped_count=0, truncated=False)
        if page["items"]:
            row, = page["items"]
            require(row["sequence"] > after, "stalled capture cursor")
            rows.append(row)
            after = row["sequence"]
        if not page["has_more"]:
            return rows
        require(page["items"], "empty capture page")


def notifications(api, pool):
    destinations = api("sim/notifications/destinations")
    ids = {r["key"]: identity(r["destination_id"], "ndst") for r in destinations}
    require(len(destinations) == 5 and ids.keys() == {
        "accepted", "rejected", "held", "not-sent", "unknown"
    }, "destination keys")
    public = api.items("notification-destinations")
    require(len(public) == 5 and {d["id"] for d in public if d["available"]} == set(ids.values()),
            "destination inventory")
    destination = ids["accepted"]
    path = f"notification-destinations/{destination}/notifications"
    first_deadline = None
    for held in (False, True):
        message = dict(title="Synthetic", message="held" if held else "test delivery")
        behavior = dict(outcome="accepted", hold=held)
        if held:
            changed = api(f"sim/notifications/destinations/{destination}/behavior", "PUT", behavior)
            fields(changed, **behavior)
        pending = pool.submit(api, path, "POST", message, 201)
        if held:
            while True:
                rows = captures(api)
                if len(rows) == 2:
                    break
                require(not pending.done(), "held delivery completed before release")
            attempt = identity(rows[-1]["attempt_id"], "ntf")
            fields(rows[-1], finished_at=None, behavior=behavior)
            running = api("notifications/" + attempt)
            fields(running, status="running", id=attempt)
            fields(rows[-1], deadline=running["deadline"])
            fields(rows[0], deadline=first_deadline)
            api(f"{CAPTURES}/{attempt}/release", "POST", status=204)
        reply = pending.result()
        attempt_id = identity(reply["id"], "ntf")
        if held:
            require(attempt_id == attempt, "released wrong Attempt")
        completed = api("notifications/" + attempt_id)
        for result in (reply, completed):
            fields(result, id=attempt_id, destination_id=destination, status="accepted", **message)
            require(result["completed_at"] and "receipt" not in result, "receiptless acceptance")
        fields(reply, deadline=completed["deadline"])
        if held:
            fields(completed, deadline=running["deadline"])
        rows = captures(api)
        require(len(rows) == 1 + int(held) and rows[-1]["finished_at"], "capture completion")
        fields(rows[-1], adapter_id=HEALTHY, local_key="accepted", destination_id=destination,
               attempt_id=attempt_id, behavior=behavior, message={"Title": "Synthetic", "Text": message["message"]},
               deadline=completed["deadline"])
        if not held:
            first_deadline = rows[-1]["deadline"]


def functions(api, pool):
    catalog = {r["function_key"]: r for r in api.items(FUNCTIONS)}
    require(catalog.keys() == {"inspect", "fail", "not-executed", "unknown", "hold"}, "Function keys")
    descriptor = catalog["hold"]
    fields(descriptor, callable=True, adapter_id=HEALTHY)
    body = dict(catalog_revision=descriptor["catalog_revision"], arguments={"test": True})
    pending = pool.submit(api, FUNCTIONS + "/hold/invocations", "POST", body)
    while True:
        rows = api(PENDING)
        if rows:
            break
        require(not pending.done(), "held invocation completed before release")
    row, = rows
    fields(row, adapter_id=HEALTHY)
    invocation = identity(row["invocation_id"], "afi")
    path = "adapter-function-invocations/" + invocation
    expected = dict(id=invocation, function_key="hold", adapter_id=HEALTHY, **body)
    fields(api(path), status="running", completed_at=None, **expected)
    api(f"{PENDING}/{invocation}/release", "POST", status=204)
    for result in (pending.result(), api(path)):
        fields(result, status="succeeded", result={}, **expected)
        require(result["completed_at"], "missing invocation completion")
    require(api(PENDING) == [], "released Function still pending")


def exercise(api, index):

    def entity(profile, binding, key="power"):
        return index["sim-" + profile, "simulated-" + binding, key]["id"]

    power = entity("healthy", "air-purifier")
    explicit_null(api, power)
    action = entity("healthy", "light", "effect")
    temperature = entity("unavailable", "unavailable-light", "temperature")
    with api.facts() as stream:
        action_publish(api, action)
        # A later committed reading bounds the check for unwanted action Facts.
        report = unavailable_publish(api, temperature)
        fact(stream, temperature, report, 0, forbidden=action, kind="reading",
             disposition="applied", value=35000)
    publications(api, power, entity("healthy", "button", "events"))
    command(api, power, "set", {"value": True}, "satisfied")
    command(api, entity("healthy", "garage-door", "door"), "stop", {}, "dispatched")
    command(api, entity("unavailable", "unavailable-light"), "set", {"value": False}, "satisfied")
    command(api, entity("rejecting", "rejecting-light"), "set", {"value": True},
            "rejected", 502, "upstream rejected command", "upstream_rejected")
    command(api, entity("timeout", "timeout-light"), "set", {"value": True},
            "outcome_timeout", 504, "command outcome timed out", "outcome_timeout")
    with ThreadPoolExecutor(max_workers=1) as pool:
        notifications(api, pool)
        functions(api, pool)
