"""Call journey(kind) once per fresh isolated case with a D3 host controller."""
from concurrent.futures import ThreadPoolExecutor
from contextlib import closing
from http.client import HTTPConnection
import json
from time import monotonic

from household import credential, fields, host, inline, items, request, wait_ready
from messaging_peer import RECIPIENT, TITLE, TOKEN, peers
from providers import DISCORD, WEBHOOK, require

FUNCTION = "adapters/discord-main/functions/send_message"


def _configure(kind):
    if kind == "discord":
        credential("webhook", f"https://{DISCORD}{WEBHOOK}")
        settings = """\
      destinations:
        household:
          name: Fixture alerts
          webhook_url_file: /case/webhook"""
    else:
        credential("token", TOKEN)
        settings = f"""\
      recipient_id: {RECIPIENT}
      token_file: /case/token
      destination:
        key: household
        name: Fixture alerts"""
    inline(kind, kind, f"{kind}-main", settings)


def _ready(kind):
    until = monotonic() + 10
    while monotonic() < until:
        destinations = items("notification-destinations")
        if not destinations or not destinations[0]["available"]:
            continue
        destination, = destinations
        fields(destination, name="Fixture alerts", available=True)
        if kind == "whatsapp":
            return destination["id"], None
        functions = items("adapters/discord-main/functions")
        if functions and functions[0]["callable"]:
            function, = functions
            fields(function, function_key="send_message", callable=True)
            return destination["id"], function["catalog_revision"]
    raise TimeoutError("messaging registration")


def _notify(destination, message, status, evidence):
    result = request(f"notification-destinations/{destination}/notifications",
                     {"title": TITLE, "message": message})
    fields(result, destination_id=destination, title=TITLE, message=message, status=status)
    if status == "accepted":
        fields(result, receipt=evidence)
        require("reason_code" not in result, "unexpected rejection")
    else:
        fields(result, reason_code=evidence)
        require("receipt" not in result, "unexpected receipt")
    require(result["completed_at"] and request("notifications/" + result["id"]) == result,
            "notification persistence")


def _invoke(revision, text, receipt):
    body = {"catalog_revision": revision,
            "arguments": {"destination": "household", "title": TITLE, "text": text}}
    with closing(HTTPConnection("hearthd", 8080, timeout=5)) as conn:
        conn.request("POST", "/v1/" + FUNCTION + "/invocations", json.dumps(body),
                     {"Content-Type": "application/json"})
        response = conn.getresponse()
        require(response.status == 200, "invocation HTTP response")
        result = json.load(response)
    fields(result, status="succeeded", catalog_revision=revision,
           result={"destination": "household", "receipt": receipt, "status": "sent"})


def _overlap(gate, held, independent):
    with ThreadPoolExecutor(max_workers=1) as pool:
        pending = pool.submit(held)
        try:
            require(gate.arrived.wait(2), "missing held request")
            independent()
            require(not pending.done(), "held operation finished early")
        finally:
            gate.release.set()
        pending.result(timeout=3)


def journey(kind, fixture=peers, control=host):
    """Controller acknowledges START create and STOP. Caller supplies outer watchdog."""
    require(kind in ("discord", "whatsapp"), "unknown messaging fixture")
    with fixture(kind) as gates:
        _configure(kind)
        control("START create")
        try:
            wait_ready()
            destination, revision = _ready(kind)

            def send(message, evidence, status="accepted"):
                _notify(destination, message, status, evidence)

            if kind == "discord":
                _overlap(gates["held notification"],
                         lambda: send("held notification", "10001"),
                         lambda: _invoke(revision, "independent function", "10002"))
                _overlap(gates["held function"],
                         lambda: _invoke(revision, "held function", "10003"),
                         lambda: send("independent notification", "10004"))
            else:
                _overlap(gates["first"], lambda: send("first", "wamid.first"),
                         lambda: send("busy", "adapter_busy", "not_sent"))
                send("second", "wamid.second")
                send("redirect", "provider_error", "unknown")
                send("lost", "transport_error", "unknown")
                send("invalid", "invalid_response", "unknown")
                send("limited", "provider_rate_limited", "rejected")
                send("recovered", "wamid.recovered")
        finally:
            control("STOP")
