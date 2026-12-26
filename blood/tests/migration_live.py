"""Public HTTP checks for migrated v0.46 Function and household captures."""

import json
import signal
import socket
from pathlib import Path

import lifecycle


ADAPTER = "sim-functions"
AUTOMATION = "aut_01a2b07e-b3ac-7b33-bdff-f9feb7517543"
OLD_RUN = "arn_01a2b07e-b3af-7933-bb5c-d9f1d5113137"
OLD_INVOCATION = "afi_01a2b07e-b3b0-7274-80d6-26e7c448796f"
OLD_REVISION = "afc_01980000-0000-7000-8000-000000000001"
PINNED = "sha256-v1:1e7e7e5ab787a0ff230c59ebad4a0448c8f4e237c55267340a7e647838b2debc"
CHANGED = "sha256-v1:80e261c79f66f4bc27c1f9e10bb7199dcc8609153fd5121150e7af54ac844f0b"
DESCRIPTION = "Echo the invocation arguments as the successful result."
DEFINITION = {
    "name": "Inspect simulator arguments",
    "enabled": True,
    "triggers": [],
    "steps": [{
        "id": "inspect", "kind": "function", "adapter_id": ADAPTER,
        "function_key": "inspect", "contract_fingerprint": PINNED,
        "arguments": {"n": 42},
    }],
}
OLD_INVOCATION_BODY = {
    "id": OLD_INVOCATION,
    "adapter_id": ADAPTER,
    "function_key": "inspect",
    "catalog_revision": OLD_REVISION,
    "arguments": {"n": 42},
    "status": "succeeded",
    "result": {"n": 42},
    "started_at": "2026-12-26T03:57:03.280508Z",
    "deadline": "2026-12-26T03:57:04.280508Z",
    "completed_at": "2026-12-26T03:57:03.280679Z",
}
OLD_STEP = {
    "step_id": "inspect",
    "sequence": 0,
    "kind": "function",
    "phase": "succeeded",
    "started_at": "2026-12-26T03:57:03.280161Z",
    "completed_at": "2026-12-26T03:57:03.280778Z",
    "evidence": {
        "inputs": {"arguments": {"n": 42}},
        "output": {"n": 42},
        "invocation_id": OLD_INVOCATION,
        "catalog_revision": OLD_REVISION,
        "invocation_outcome": "succeeded",
    },
}

CONVERSATION = "aconv_01a2b07e5d297b1fa1b9844f71e69e43"
DASHBOARD = "dash_01a2b07e-5d25-7e5f-bcf7-416088543bee"
ARTIFACT_ID = "view_01a2b07e-5d2f-7743-9b41-20f3902a4b16"
FIRST_VIEW = {
    "schema_version": 1,
    "catalog_version": "hearth.dashboard/v1",
    "title": "First",
    "spec": {
        "elements": {
            "a": {"props": {"text": "Hello"}, "type": "Note"},
            "root": {"children": ["a"], "props": {"gap": "small"}, "type": "Stack"},
        },
        "root": "root",
    },
}
LEGACY_VIEW = {
    "schema_version": 1,
    "catalog_version": "hearth.dashboard/v1",
    "title": "Legacy notes",
    "spec": {
        "elements": {
            "a": {"props": {"text": "Hello"}, "type": "Note"},
            "root": {"children": ["a"], "props": {"gap": "small"}, "type": "Stack"},
        },
        "root": "root",
    },
}
ARTIFACT = {"kind": "hearth.view", "artifact_id": ARTIFACT_ID, "definition": LEGACY_VIEW}
DASHBOARD_BODY = {
    "id": DASHBOARD,
    "revision": 2,
    "definition": LEGACY_VIEW,
    "created_at": "2026-12-26T03:56:41.125942Z",
    "updated_at": "2026-12-26T03:56:41.136278Z",
}
ATTEMPT = "ntf_01a2b07e-5d30-7d98-bc87-a2a5febf678c"
DESTINATION = "ndst_01a2b07e-5d30-7c3c-bf29-ffe55581e6d2"
ATTEMPT_BODY = {
    "id": ATTEMPT,
    "destination_id": DESTINATION,
    "destination_name": "Home",
    "title": "Notes",
    "message": "Dashboard updated.",
    "status": "accepted",
    "started_at": "2026-12-26T03:56:41.136891Z",
    "deadline": "2026-12-26T03:56:51.136891Z",
    "completed_at": "2026-12-26T03:56:41.136983Z",
    "receipt": "synthetic-receipt-001",
}
MESSAGE_3 = {
    "message_id": 3,
    "role": "tool",
    "tool_calls": None,
    "tool_call_id": "legacy-edit",
    "tool_name": "compose_view",
    "artifacts": [ARTIFACT],
    "created_at": "2026-12-26T03:56:41.135486Z",
}
MESSAGES_HEAD = [
    {
        "message_id": 1,
        "role": "user",
        "content": "Rename this draft to Legacy notes.",
        "tool_calls": None,
        "view_context": {"definition": FIRST_VIEW},
        "created_at": "2026-12-26T03:56:41.131771Z",
    },
    {
        "message_id": 2,
        "role": "assistant",
        "content": "",
        "tool_calls": ["compose_view"],
        "calls": [{
            "id": "legacy-edit",
            "name": "compose_view",
            "arguments": '{"mode":"edit","changes":[{"op":"set_title","title":"Legacy notes"}]}',
        }],
        "created_at": "2026-12-26T03:56:41.134484Z",
    },
]
MESSAGE_4 = {
    "message_id": 4,
    "role": "assistant",
    "content": "Draft updated.",
    "tool_calls": None,
    "created_at": "2026-12-26T03:56:41.135698Z",
}
CONVERSATION_SUMMARY = {
    "id": CONVERSATION,
    "created_at": "2026-12-26T03:56:41.12973Z",
    "message_count": 4,
    "last_message_at": "2026-12-26T03:56:41.135698Z",
    "preview": "Rename this draft to Legacy notes.",
}


def require(ok, message):
    if not ok:
        raise AssertionError(message)


def clone_case(binary, database, scratch, name):
    for path in (binary, database, scratch):
        require(path.is_absolute(), f"{path}: expected an absolute path")
    require(binary.is_file(), f"{binary}: missing release binary")
    require(database.is_file(), f"{database}: missing migrated database")
    require(not any(Path(f"{database}{suffix}").exists()
                    for suffix in ("-wal", "-shm", "-journal")),
            "expected stopped database without sidecars")
    original = database.read_bytes()
    work = scratch / name
    work.mkdir(parents=True, exist_ok=False)
    clone = work / "hearthd.db"
    clone.write_bytes(original)
    return work, clone, original


def unchanged(database, original):
    require(database.is_file() and database.read_bytes() == original,
            "input database changed")
    require(not any(Path(f"{database}{suffix}").exists()
                    for suffix in ("-wal", "-shm", "-journal")),
            "input database gained sidecars")


def port():
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]


def configure(work, clone, adapters):
    address = port()
    config = work / "hearthd.yaml"
    config.write_text(
        f"http_addr: 127.0.0.1:{address}\n"
        f"sqlite_path: {clone}\n"
        "household_timezone: UTC\n"
        + adapters
        + "agent:\n"
        "  base_url: https://127.0.0.1:1\n"
        "  starter_questions: {enabled: false}\n"
    )
    return config, address


def function_adapters(timeout_ms):
    return (
        "adapters:\n"
        "  - kind: simulator\n"
        f"    adapter_id: {ADAPTER}\n"
        "    settings:\n"
        "      devices: []\n"
        "      functions:\n"
        "        - key: inspect\n"
        f"          description: {DESCRIPTION}\n"
        "          input_schema: {type: object, additionalProperties: true}\n"
        "          output_schema: {type: object, additionalProperties: true}\n"
        f"          timeout_ms: {timeout_ms}\n"
        "          echo_arguments: true\n"
    )


def wait_function(address, deadline, timeout_ms):
    while True:
        item = lifecycle.document(
            address, f"/v1/adapters/{ADAPTER}/functions/inspect", deadline)
        if item.get("callable") is True and item.get("timeout_ms") == timeout_ms:
            require(item.get("adapter_id") == ADAPTER
                    and item.get("function_key") == "inspect"
                    and item.get("description") == DESCRIPTION
                    and item.get("input_schema") == {
                        "type": "object", "additionalProperties": True}
                    and item.get("output_schema") == {
                        "type": "object", "additionalProperties": True},
                    "unexpected re-registered Function descriptor")
            return item
        lifecycle.remaining(deadline)


def wait_run(address, deadline, run_id):
    while True:
        entry = lifecycle.document(
            address, f"/v1/automations/{AUTOMATION}/history/{run_id}", deadline)
        require(entry.get("kind") == "run", "unexpected history detail kind")
        if entry["run"]["status"] != "running":
            return entry
        lifecycle.remaining(deadline)


def history_ids(address, deadline):
    page = lifecycle.document(
        address, f"/v1/automations/{AUTOMATION}/history?filter=all", deadline)
    require(not page.get("next_cursor"), "unexpected history pagination")
    return [item["id"] for item in page["items"]]


def invocation_items(address, deadline):
    page = lifecycle.document(
        address, f"/v1/adapters/{ADAPTER}/function-invocations?limit=200", deadline)
    require(not page.get("next_cursor"), "unexpected invocation pagination")
    return page["items"]


def check_old_run(address, deadline):
    entry = lifecycle.document(
        address, f"/v1/automations/{AUTOMATION}/history/{OLD_RUN}", deadline)
    require(entry.get("kind") == "run", "retained Run lost")
    run = entry["run"]
    require(
        run.get("id") == OLD_RUN and run.get("automation_id") == AUTOMATION
        and run.get("revision") == 1 and run.get("status") == "succeeded"
        and "failure_code" not in run
        and run.get("cause") == {"kind": "manual"}
        and run.get("matched_trigger_ids") == []
        and run.get("started_at") == "2026-12-26T03:57:03.276593Z"
        and run.get("completed_at") == "2026-12-26T03:57:03.281146Z"
        and run.get("snapshot") == DEFINITION
        and run.get("data_evidence") == "recorded",
        "retained Run changed",
    )
    require(run.get("executions") == [OLD_STEP], "retained Function Step changed")
    require(lifecycle.document(
        address, f"/v1/adapter-function-invocations/{OLD_INVOCATION}", deadline
    ) == OLD_INVOCATION_BODY, "retained Invocation changed")


def manual(address, deadline):
    accepted = lifecycle.document(
        address, f"/v1/automations/{AUTOMATION}/runs", deadline, 202, post={})
    run_id = accepted.get("id")
    require(isinstance(run_id, str) and run_id.startswith("arn_")
            and run_id != OLD_RUN
            and accepted.get("automation_id") == AUTOMATION
            and accepted.get("status") == "running"
            and accepted.get("cause") == {"kind": "manual"},
            "unexpected manual Run admission")
    return wait_run(address, deadline, run_id)


def check_functions(binary, database, scratch):
    work, clone, original = clone_case(binary, database, scratch, "functions-unchanged")
    config, address = configure(work, clone, function_adapters(1000))
    state = {}

    def first(port, deadline):
        current = wait_function(port, deadline, 1000)
        require(current["contract_fingerprint"] == PINNED
                and current["catalog_revision"] != OLD_REVISION,
                "unchanged Function was not freshly registered")
        check_old_run(port, deadline)
        require(invocation_items(port, deadline) == [OLD_INVOCATION_BODY],
                "unexpected retained Invocation inventory")
        require(history_ids(port, deadline) == [OLD_RUN],
                "unexpected retained Run inventory")

        entry = manual(port, deadline)
        run = entry["run"]
        new_run = run.get("id")
        require(run.get("status") == "succeeded" and "failure_code" not in run
                and run.get("cause") == {"kind": "manual"}
                and run.get("matched_trigger_ids") == []
                and run.get("snapshot") == DEFINITION,
                "fresh pinned Function Step did not succeed")
        executions = run.get("executions")
        require(isinstance(executions, list) and len(executions) == 1,
                "unexpected fresh Step count")
        step = executions[0]
        evidence = step.get("evidence")
        require(step.get("step_id") == "inspect" and step.get("sequence") == 0
                and step.get("kind") == "function" and step.get("phase") == "succeeded"
                and step.get("started_at") and step.get("completed_at")
                and isinstance(evidence, dict),
                "malformed fresh Function Step")
        new_invocation = evidence.get("invocation_id")
        require(isinstance(new_invocation, str) and new_invocation.startswith("afi_")
                and new_invocation != OLD_INVOCATION
                and evidence.get("inputs") == {"arguments": {"n": 42}}
                and evidence.get("output") == {"n": 42}
                and evidence.get("catalog_revision") == current["catalog_revision"]
                and evidence.get("invocation_outcome") == "succeeded",
                "unexpected fresh Function proof")
        invocation = lifecycle.document(
            port, f"/v1/adapter-function-invocations/{new_invocation}", deadline)
        require(
            invocation.get("id") == new_invocation
            and invocation.get("adapter_id") == ADAPTER
            and invocation.get("function_key") == "inspect"
            and invocation.get("catalog_revision") == current["catalog_revision"]
            and invocation.get("arguments") == {"n": 42}
            and invocation.get("status") == "succeeded"
            and invocation.get("result") == {"n": 42}
            and invocation.get("started_at") and invocation.get("deadline")
            and invocation.get("completed_at"),
            "fresh Invocation result or identity changed",
        )
        state.update(run=new_run, invocation=new_invocation,
                     revision=current["catalog_revision"], invocation_body=invocation,
                     step=step, run_body=run)
        check_old_run(port, deadline)

    lifecycle.run("migrated functions", binary, config, stop=signal.SIGTERM,
                  port=address, simulator=first)

    def second(port, deadline):
        current = wait_function(port, deadline, 1000)
        require(current["contract_fingerprint"] == PINNED,
                "second boot changed pinned contract")
        check_old_run(port, deadline)
        require(lifecycle.document(
            port, f"/v1/adapter-function-invocations/{state['invocation']}", deadline
        ) == state["invocation_body"], "fresh Invocation did not persist")
        entry = lifecycle.document(
            port, f"/v1/automations/{AUTOMATION}/history/{state['run']}", deadline)
        require(entry.get("kind") == "run"
                and entry["run"].get("status") == "succeeded"
                and entry["run"].get("executions") == [state["step"]],
                "fresh Run did not persist")
        require(set(history_ids(port, deadline)) == {OLD_RUN, state["run"]},
                "second boot replayed or dropped Runs")
        require({item["id"] for item in invocation_items(port, deadline)}
                == {OLD_INVOCATION, state["invocation"]},
                "second boot replayed or dropped Invocations")

    lifecycle.run("migrated functions reboot", binary, config,
                  stop=signal.SIGTERM, port=address, simulator=second)
    unchanged(database, original)

    work, clone, original = clone_case(binary, database, scratch, "functions-changed")
    config, address = configure(work, clone, function_adapters(1001))

    def changed(port, deadline):
        current = wait_function(port, deadline, 1001)
        require(current["contract_fingerprint"] == CHANGED
                and current["catalog_revision"] != OLD_REVISION,
                "changed timeout was not re-registered")
        check_old_run(port, deadline)
        require(invocation_items(port, deadline) == [OLD_INVOCATION_BODY],
                "changed re-registration dispatched before a Run")

        entry = manual(port, deadline)
        run = entry["run"]
        new_run = run.get("id")
        require(run.get("status") == "failed"
                and run.get("failure_code") == "function_contract_changed"
                and run.get("cause") == {"kind": "manual"}
                and run.get("matched_trigger_ids") == []
                and run.get("snapshot") == DEFINITION,
                "changed timeout did not reject the pinned Step")
        executions = run.get("executions")
        require(isinstance(executions, list) and len(executions) == 1,
                "unexpected rejected Step count")
        step = executions[0]
        evidence = step.get("evidence")
        require(step.get("step_id") == "inspect" and step.get("sequence") == 0
                and step.get("kind") == "function" and step.get("phase") == "failed"
                and step.get("started_at") and step.get("completed_at")
                and isinstance(evidence, dict),
                "malformed rejected Function Step")
        reserved = evidence.get("invocation_id")
        require(isinstance(reserved, str) and reserved.startswith("afi_")
                and reserved != OLD_INVOCATION
                and set(evidence) == {"inputs", "invocation_id", "reason_code"}
                and evidence.get("inputs") == {"arguments": {"n": 42}}
                and evidence.get("reason_code") == "function_contract_changed",
                "unexpected changed-contract evidence")
        require(lifecycle.document(
            port, f"/v1/adapter-function-invocations/{reserved}", deadline, 404
        ) == {
            "title": "Not Found", "status": 404,
            "detail": "function invocation not found", "code": "invocation_not_found",
        }, "rejected Step retained an Invocation")
        require(invocation_items(port, deadline) == [OLD_INVOCATION_BODY],
                "changed-timeout rejection dispatched an Invocation")
        ids = history_ids(port, deadline)
        require(len(ids) == 2 and set(ids) == {OLD_RUN, new_run},
                "changed-timeout rejection duplicated Runs")
        check_old_run(port, deadline)

    lifecycle.run("migrated changed function", binary, config,
                  stop=signal.SIGTERM, port=address, simulator=changed)
    unchanged(database, original)


def check_records(binary, database, scratch):
    work, clone, original = clone_case(binary, database, scratch, "records")
    config, address = configure(work, clone, "adapters: []\n")
    observed = []

    def verify(port, deadline):
        dashboard = lifecycle.document(
            port, f"/v1/dashboards/{DASHBOARD}", deadline)
        require(dashboard == DASHBOARD_BODY, "retained dashboard changed")
        library = lifecycle.document(port, "/v1/dashboards", deadline)
        require(len(library.get("items", [])) == 1
                and library["items"][0]["id"] == DASHBOARD
                and library["items"][0]["title"] == "Legacy notes"
                and library["items"][0]["revision"] == 2
                and not library.get("next_cursor"),
                "retained dashboard inventory changed")

        conversations = lifecycle.document(port, "/v1/agent/conversations", deadline)
        require(conversations == {"conversations": [CONVERSATION_SUMMARY]},
                "retained Agent conversation list changed")
        history = lifecycle.document(
            port, f"/v1/agent/conversations/{CONVERSATION}/messages", deadline)
        require(history.get("turn", None) is None, "retained Agent turn is active")
        messages = history.get("messages")
        require(isinstance(messages, list) and len(messages) == 4,
                "retained Agent history length changed")
        require(messages[:2] == MESSAGES_HEAD and messages[3] == MESSAGE_4,
                "retained Agent messages changed")
        tool = messages[2]
        require(isinstance(tool.get("content"), str)
                and json.loads(tool["content"]) == ARTIFACT,
                "retained Agent artifact content changed")
        require({key: value for key, value in tool.items() if key != "content"}
                == MESSAGE_3, "retained Agent artifact presentation changed")

        attempt = lifecycle.document(
            port, f"/v1/notifications/{ATTEMPT}", deadline)
        require(attempt == ATTEMPT_BODY, "retained notification receipt changed")
        require(lifecycle.document(port, "/v1/notifications", deadline)
                == {"items": [ATTEMPT_BODY], "next_cursor": None},
                "retained notification receipt list changed")
        return dashboard, conversations, history, attempt

    lifecycle.run("migrated records", binary, config, stop=signal.SIGTERM,
                  port=address, simulator=lambda port, deadline: observed.append(
                      verify(port, deadline)))
    require(len(observed) == 1, "missing first records boot")
    lifecycle.run("migrated records reboot", binary, config, stop=signal.SIGTERM,
                  port=address, simulator=lambda port, deadline: require(
                      verify(port, deadline) == observed[0],
                      "records changed on restart"))
    unchanged(database, original)
