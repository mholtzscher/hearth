"""Public D3 journey. Run only under the isolated packaged-daemon controller."""
from contextlib import closing
from datetime import datetime
from http.client import HTTPConnection
import json
import os
import signal
import sys
from time import monotonic
from urllib.parse import urlencode

from providers import (CASE, DISCORD, HOME, MESSAGE, NORTH, RECEIPT, TITLE,
                       WEBHOOK, providers, require)


def credential(name, value):
    """Create a synthetic daemon-only file in the fresh case volume."""
    path = CASE / name
    with os.fdopen(os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600), "w") as stream:
        stream.write(value)
        stream.flush()
        os.fchown(stream.fileno(), 65532, 65532)
    return path


def inline(name, kind, adapter_id, settings):
    """Write a single Adapter with a six-space-indented settings block."""
    (CASE / "hearthd.yaml").write_text(f"""\
http_addr: 0.0.0.0:8080
household_timezone: UTC
sqlite_path: /case/{name}.db
agent:
  starter_questions:
    enabled: false
adapters:
  - kind: {kind}
    adapter_id: {adapter_id}
    settings:
{settings.rstrip()}
""")


def configure(name):
    # Host supplies HOME_WEATHER_KEY=test-weather-key and
    # HEARTH_OPENAI_API_KEY=test-model-key only to hearthd.
    (CASE / "hearthd.yaml").write_text(f"""\
http_addr: 0.0.0.0:8080
household_timezone: UTC
sqlite_path: /case/{name}.db
agent:
  starter_questions:
    enabled: false
adapters:
  - kind: accuweather
    adapter_id: accuweather-home
    settings:
      api_key_env: HOME_WEATHER_KEY
      location: {{name: Home Allergy, latitude: 45.42, longitude: -75.69}}
      poll_interval: 1h
  - kind: accuweather
    adapter_id: accuweather-north
    settings:
      api_key_env: HOME_WEATHER_KEY
      location: {{name: North Allergy, latitude: 46.42, longitude: -75.69}}
      poll_interval: 1h
  - kind: discord
    adapter_id: discord-main
    settings:
      destinations:
        household:
          name: Household alerts
          webhook_url_file: /case/webhook
""")


def host(command):
    print(command, flush=True)
    require(sys.stdin.readline() == "OK\n", "host acknowledgement")


def watchdog(signum, frame):
    raise TimeoutError("journey watchdog")


def request(path, data=None):
    with closing(HTTPConnection("hearthd", 8080, timeout=3)) as conn:
        if data is None:
            conn.request("GET", "/v1/" + path)
        else:
            conn.request("POST", "/v1/" + path, json.dumps(data),
                         {"Content-Type": "application/json"})
        response = conn.getresponse()
        require(response.status == (200 if data is None else 201),
                f"{path.split('/')[0].split('?')[0]} HTTP {response.status}")
        return json.load(response)


def items(path, **params):
    result = []
    seen = set()
    while True:
        page = request(path + ("?" + urlencode(params) if params else ""))
        result.extend(page["items"])
        cursor = page.get("next_cursor")
        if not cursor:
            return result
        require(cursor not in seen, "repeated cursor")
        seen.add(cursor)
        params["cursor"] = cursor


def fields(obj, **expected):
    for key, value in expected.items():
        actual = obj[key]
        numeric = type(value) is int and type(actual) is float
        require(actual == value and (numeric or type(actual) is type(value)),
                f"unexpected {key}")


def stations():
    trees = {}
    for row in items("entities", units="canonical"):
        if row["adapter_name"] != "Tree Pollen Level":
            continue
        fields(row, type="hearth.numericsensor/v1")
        fields(row["support"]["state"], quantity_kind="category_level",
               unit="1", minimum=1, maximum=5)
        adapter = row["adapter_id"]
        require(adapter not in trees, "duplicate Tree")
        trees[adapter] = row
    require(trees.keys() == {"accuweather-home", "accuweather-north"}, "Tree adapters")
    home, north = trees["accuweather-home"], trees["accuweather-north"]
    require(home["id"] != north["id"], "station identity")
    return home, north


def wait_ready():
    deadline = monotonic() + 10
    while (remaining := deadline - monotonic()) > 0:
        with closing(HTTPConnection("hearthd", 8080, timeout=min(3, remaining))) as conn:
            try:
                conn.connect()
            except ConnectionRefusedError:
                continue
            conn.request("GET", "/readyz")
            response = conn.getresponse()
            require(response.status in (200, 503), "unexpected readiness HTTP status")
            if response.status == 200:
                require(json.load(response) == {"status": "ready"}, "invalid readiness")
                return
            require(json.load(response) == {"status": "not_ready"}, "invalid startup status")
    raise TimeoutError("Core readiness")


def start(x, mode):
    signal.alarm(30)
    host("START " + mode)
    wait_ready()
    if mode == "create":
        require(x.location.arrived.wait(7), "missing location")
        registered = stations()
        x.location.release.set()
    for gate in x.forecasts.values():
        require(gate.arrived.wait(7 if x.deadline is None else x.remaining()),
                "missing forecast")
    x.remaining()
    trees = stations()
    if mode == "create":
        for before, after in zip(registered, trees):
            fields(before, id=after["id"], state=None)
    return trees


def save(home, north):
    require(home["state"] is None and north["state"] is None, "premature reading")
    while True:
        destinations = items("notification-destinations")
        if destinations and destinations[0]["available"]:
            break
    destination, = destinations
    fields(destination, name="Household alerts", available=True)
    definition = {
        "name": TITLE, "enabled": True,
        "triggers": [{
            "id": "tree-high", "kind": "observation", "entity_id": home["id"],
            "dispositions": ["applied"],
            "comparisons": [{"value_pointer": "", "operator": "gte", "operand": 4}],
        }],
        "steps": [{
            "id": "notify", "kind": "notification", "destination_id": destination["id"],
            "title": TITLE, "message": MESSAGE,
        }],
    }
    saved = request("automations", definition)
    fields(saved["definition"], **definition)
    return saved


def reading(entity, value):
    state = entity["state"]
    fields(state, value=value)
    history, = items(f"entities/{entity['id']}/state/history", disposition="all")
    fields(history, disposition="applied", observation_id=state["observation_id"], value=value)
    return state["observation_id"]


def lifecycle(phase, summary, run, step, attempt, listed):
    proof = step["evidence"]
    if phase == "running":
        for record in (summary, run, step):
            require("completed_at" not in record, "premature completion")
        for record in (attempt, listed):
            fields(record, completed_at=None)
        require("outcome" not in proof, "premature outcome")
    else:
        for record in (summary, run, step, attempt, listed):
            timestamp = record["completed_at"]
            require(isinstance(timestamp, str) and "T" in timestamp
                    and datetime.fromisoformat(timestamp.replace("Z", "+00:00")).tzinfo
                    is not None, "invalid completion timestamp")
        fields(summary, completed_at=run["completed_at"])
    if phase == "interrupted":
        fields(run, failure_code="core_restarted")
    else:
        require("failure_code" not in run, "unexpected Run failure")
        for record in (proof, attempt, listed):
            require("reason_code" not in record, "unexpected failure reason")


def evidence(saved, observation, phase):
    # v0.46.0 automation-history.schema.json and notifications/httpapi.
    path = f"automations/{saved['id']}/history"
    while True:
        # Run timing is part of the activity view, not the compact history list.
        summary, = items(path, filter="all")
        if phase == "succeeded" and summary["status"] == "running":
            continue
        break
    fields(summary, kind="run", status=phase)
    detail = request(path + "/" + summary["id"])
    fields(detail, kind="run")
    require('"receipt"' not in json.dumps([summary, detail])
            and f'"{RECEIPT}"' not in json.dumps([summary, detail]), "Run leaked receipt")
    run = detail["run"]
    fields(run, id=summary["id"], automation_id=saved["id"], revision=saved["revision"],
           status=phase, matched_trigger_ids=["tree-high"], snapshot=saved["definition"])
    fields(run["cause"], kind="device_fact")
    fields(summary, cause=run["cause"])
    fact = run["cause"]["fact"]
    fields(fact, family="observation", disposition="applied", value=4,
           observation_id=observation, entity_id=run["snapshot"]["triggers"][0]["entity_id"])
    require(isinstance(fact["fact_id"], str) and fact["fact_id"].strip(), "missing Fact ID")
    emitted = fact["emitted_at"]
    require(isinstance(emitted, str) and "T" in emitted
            and datetime.fromisoformat(emitted.replace("Z", "+00:00")).tzinfo is not None,
            "invalid Fact timestamp")
    step, = run["executions"]
    fields(step, kind="notification", step_id="notify", phase=phase)
    proof = step["evidence"]
    attempt_id = proof["attempt_id"]
    attempt = request("notifications/" + attempt_id)
    listed, = items("notifications")
    fields(listed, **{k: v for k, v in attempt.items() if k != "$schema"})
    destination = saved["definition"]["steps"][0]["destination_id"]
    fields(attempt, id=attempt_id, destination_id=destination, title=TITLE, message=MESSAGE)
    lifecycle(phase, summary, run, step, attempt, listed)
    if phase == "succeeded":
        fields(proof, outcome="accepted")
        fields(attempt, status="accepted", receipt=RECEIPT)
    else:
        require("receipt" not in attempt and "receipt" not in listed
                and "outcome" not in proof, "unproven acceptance")
        if phase == "interrupted":
            fields(proof, reason_code="core_restarted")
            fields(attempt, status="unknown", reason_code="core_restarted")
        else:
            fields(attempt, status="running", completed_at=None)
    return run["id"], attempt_id, fact["fact_id"], emitted


def journey(crash):
    with providers(crash) as x:
        configure("crash" if crash else "live")
        home, north = start(x, "create")
        saved = save(home, north)
        x.forecasts[HOME].release.set()
        require(x.post.arrived.wait(x.remaining()), "missing Discord submission")
        current, pending = stations()
        fields(current, id=home["id"])
        fields(pending, id=north["id"], state=None)
        observation = reading(current, 4)
        links = evidence(saved, observation, "running")
        if crash:
            x.check_pending()
            host("KILL")
            x.observe_close()
            x.restart()
            current, pending = start(x, "existing")
            fields(current, id=home["id"])
            fields(pending, id=north["id"], state=None)
            require(reading(current, 4) == observation, "lost committed Home reading")
            require(evidence(saved, observation, "interrupted") == links, "replayed work")
            x.teardown.set()
            for gate in x.forecasts.values():
                gate.release.set()
        else:
            x.forecasts[NORTH].release.set()
            while True:
                _, current = stations()
                fields(current, id=north["id"])
                if current["state"] is not None:
                    break
            require(reading(current, 2) != observation, "shared Observation")
            require(evidence(saved, observation, "running") == links, "changed active links")
            x.post.release.set()
            require(evidence(saved, observation, "succeeded") == links, "changed final links")
        x.remaining()
        signal.alarm(30)
        host("STOP")
    signal.alarm(0)


if __name__ == "__main__":
    signal.signal(signal.SIGALRM, watchdog)
    try:
        credential("webhook", f"https://{DISCORD}{WEBHOOK}")
        journey(False)
        journey(True)
    except Exception as error:
        signal.alarm(0)
        # Never interpolate exception text, response fields or request targets.
        reason = "fixture error"
        if isinstance(error, AssertionError):
            reason = "assertion"
        elif isinstance(error, TimeoutError):
            reason = "timeout"
        elif isinstance(error, (ValueError, KeyError, TypeError)):
            reason = "invalid response"
        trace = error.__traceback__
        while trace.tb_next and trace.tb_next.tb_frame.f_code.co_filename == __file__:
            trace = trace.tb_next
        print(f"household failed: {reason} (line {trace.tb_lineno})", file=sys.stderr)
        sys.exit(1)
    print("PASS", flush=True)
