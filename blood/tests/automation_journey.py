"""Public Automation journeys for lifecycle's simulator process."""

ROOT = "/v1/automations"
CALL = ("call", "sub_automation")
WAIT = ("wait", "delay")


def require(ok, message):
    if not ok:
        raise AssertionError(message)


def create(api, name, steps, **values):
    definition = dict(name=name, enabled=False, triggers=[], steps=steps, **values)
    return api(ROOT, 201, post=definition)["id"]


def manual(api, automation):
    run = api(f"{ROOT}/{automation}/runs", 202, post={})
    require(run["automation_id"] == automation and run["id"].startswith("arn_"),
            "wrong manual admission")
    return automation, run["id"]


def detail(api, key, *, parent=None, running=False):
    automation, run_id = key
    # Every request shares lifecycle's absolute watchdog. Stop on early termination too.
    while True:
        entry = api(f"{ROOT}/{automation}/history/{run_id}")
        run = entry["run"]
        if run["status"] != "running" or (running and run["executions"]):
            break
    cause = {"kind": "manual"} if parent is None else dict(
        kind="invocation", parent_automation_id=parent[0], parent_run_id=parent[1],
        parent_step_id="call",
    )
    require(entry["kind"] == "run" and (run["automation_id"], run["id"]) == key
            and run["cause"] == cause and run["matched_trigger_ids"] == []
            and run["snapshot"]["enabled"] is False and run["snapshot"]["triggers"] == []
            and run["data_evidence"] == "recorded", f"{key}: wrong provenance")
    return run


def trace(run, status, steps, failure=None):
    rows = run["executions"]
    actual = [(r["sequence"], r["step_id"], r["kind"], r["phase"]) for r in rows]
    expected = [(i, name, kind, status if i == len(steps) - 1 else "succeeded")
                for i, (name, kind) in enumerate(steps)]
    require(run["status"] == status and run.get("failure_code") == failure and actual == expected,
            f"{run['id']}: {run['status']} {run.get('failure_code')} {actual}, expected {expected}")
    return [row["evidence"] for row in rows]


def commands(api):
    page = api("/v1/commands")
    require(not page.get("next_cursor") and len(page["items"]) == 2, "unexpected Command count")
    return page["items"]


def linked(row, evidence, entity, operation, parameters, status):
    require(row["id"].startswith("cmd_") and row["id"] == evidence["command_id"]
            == evidence["verified_command_id"] and evidence["correlation_id"].startswith("cor_")
            and evidence["inputs"] == {"parameters": parameters} and row["parameters"] == parameters
            and row["entity_id"] == entity and row["operation"] == operation
            and row["status"] == evidence["command_outcome"] == status and row["completed_at"],
            f"{operation}: wrong resolved inputs, Command link or outcome")


def start(api, power, cover):
    read = dict(id="before", kind="read_state", entity_id=power["id"], value_pointer="")
    stop = dict(id="stop", kind="command", entity_id=cover["id"], operation="stop", parameters={})
    apply = dict(id="apply", kind="command", entity_id=power["id"], operation="set",
                 parameters_expr="{value: vars.left}")
    # Swapping both values catches sequential assignment in either key order.
    child = create(api, "Swap", [
        read,
        dict(id="swap", kind="set_variables", assignments_expr={
            "left": "vars.right", "right": "vars.left",
        }),
        dict(id="choose", kind="if", conditions=dict(
            id="changed", kind="expression", expr="vars.right == steps.before.output && !vars.left"),
            then=[dict(id="pause", kind="delay", duration_ms=1), apply], **{"else": [stop]}),
    ], variables={"left": True, "right": False})
    call = dict(id="call", kind="sub_automation", automation_id=child)
    parent = manual(api, create(api, "Control", [call, stop]))
    caller = detail(api, parent)
    link, dispatched = trace(caller, "succeeded", [CALL, ("stop", "command")])
    invoked = child, link["child_run_id"]
    run = detail(api, invoked, parent=parent)
    before, swap, choice, pause, satisfied = trace(run, "succeeded", [
        ("before", "read_state"), ("swap", "set_variables"), ("choose", "if"),
        ("pause", "delay"), ("apply", "command"),
    ])
    require(run["value_initialization"]["kind"] == "initialized"
            and run["value_initialization"]["values"] == {"left": True, "right": False}
            and before["output"] is True
            and before["observation"]["observation_id"] == power["state"]["observation_id"]
            and swap["values"] == {"left": False, "right": True}
            and choice["outcome"] == "then" and pause == {}, "wrong recorded value flow")
    history = commands(api)
    stopped, changed = history
    linked(changed, satisfied, power["id"], "set", {"value": False}, "satisfied")
    linked(stopped, dispatched, cover["id"], "stop", {}, "dispatched")
    state = next(item["state"] for item in api("/v1/entities?units=canonical")["items"]
                 if item["id"] == power["id"])
    require(state["value"] is False and state["observation_id"] == changed["outcome_observation_id"]
            and stopped["accepted_at"] and not stopped.get("outcome_observation_id")
            and stopped["id"] != changed["id"], "wrong effect evidence")

    # Valid reference, but its defining Step never ran.
    failed = manual(api, create(api, "Unreached output", [
        dict(id="skip", kind="if", conditions=dict(id="never", kind="expression", expr="false"),
             then=[read]),
        dict(apply, parameters_expr="{value: steps.before.output}"), stop,
    ]))
    failure = detail(api, failed)
    skipped, bad = trace(failure, "failed", [("skip", "if"), ("apply", "command")],
                         "expression_evaluation")
    require(skipped["outcome"] == "no_match" and bad == {"value_failure": {
        "field": "parameters", "failure_code": "expression_evaluation",
    }} and commands(api) == history, "failed expression reserved or sent a Command")

    slow = create(api, "Long delay", [dict(id="wait", kind="delay", duration_ms=86400000), stop])
    waiting = manual(api, create(api, "Caller", [dict(call, automation_id=slow), stop]))
    active, = trace(detail(api, waiting, running=True), "running", [CALL])
    delayed = slow, active["child_run_id"]
    trace(detail(api, delayed, parent=waiting, running=True), "running", [WAIT])
    # Returning releases lifecycle to send SIGTERM.
    return {parent: caller, invoked: run, failed: failure}, waiting, delayed, history


def recovered(api, retained):
    completed, waiting, delayed, history = retained
    for key in [*completed, waiting, delayed]:
        page = api(f"{ROOT}/{key[0]}/history")
        require(not page.get("next_cursor") and [(r["kind"], r["id"]) for r in page["items"]]
                == [("run", key[1])], f"{key}: lost or replayed Run")
        if key in completed:
            entry = api(f"{ROOT}/{key[0]}/history/{key[1]}")
            require(entry["run"] == completed[key], f"{key}: changed terminal history")
    for key, parent, step in [(waiting, None, CALL), (delayed, waiting, WAIT)]:
        run = detail(api, key, parent=parent)
        evidence, = trace(run, "interrupted", [step], "core_stopping")
        expected = {"reason_code": "core_stopping"}
        if key == waiting:
            expected["child_run_id"] = delayed[1]
        require(evidence == expected, f"{key}: lost interruption evidence")
    require(commands(api) == history, "shutdown or restart changed Command history")


def run_events(retained):
    completed, waiting, delayed, _ = retained
    for automation, run_id in [*completed, waiting, delayed]:
        run = completed.get((automation, run_id))
        fields = dict(event="automation.run_completed", automation_id=automation, run_id=run_id,
                      status=run["status"] if run else "interrupted")
        parent = run["cause"].get("parent_run_id") if run else (
            waiting[1] if run_id == delayed[1] else None)
        failure = run.get("failure_code") if run else "core_stopping"
        if parent:
            fields["parent_run_id"] = parent
        if failure:
            fields["failure_code"] = failure
        yield fields
