"""Music Assistant public journey. Only the upstream HTTP peer is scripted."""
from contextlib import closing
from http.client import HTTPConnection
import json
import signal

from household import credential, fields, host, inline, items, request, wait_ready, watchdog
from music_peer import LIMIT, TOKEN, provider
from providers import require


ADAPTER = "music-main"
PLAYER = "studio"
TARGET = dict(player_id=PLAYER)
QUEUE = dict(queue_id=PLAYER)
TRACK = "library://track/42"
VERIFY = "music/verify_item_uri"
PLAY = "player_queues/play_media"
FUNCTION = f"adapters/{ADAPTER}/functions/play_media"
INVOCATIONS = "adapter-function-invocations/"
INITIAL = dict(**TARGET, name="Studio", type="player", available=True, group_members=[],
               supported_features=["pause", "volume_set", "volume_mute"],
               playback_state="playing", volume_level=18, volume_muted=True,
               active_source=PLAYER, current_media=dict(title="Prelude", duration=180))


def post(path, body):
    with closing(HTTPConnection("hearthd", 8080, timeout=22)) as conn:
        conn.request("POST", "/v1/" + path, json.dumps(body), {"Content-Type": "application/json"})
        response = conn.getresponse()
        require(response.status == 200, "public POST status")
        data = response.read(LIMIT + 1)
        require(len(data) <= LIMIT, "public response too large")
        reply = json.loads(data)
        if path.endswith("/commands"):
            schema = "/schemas/CommandResultBody.json"
            require(response.getheader("Link") == f'<{schema}>; rel="describedBy"',
                    "Command schema link")
            require(reply.pop("$schema") == "https://hearthd:8080" + schema, "Command schema")
        else:
            # InvocationBody is an inline oneOf in the v0.46 public contract.
            require("$schema" not in reply, "unexpected invocation schema")
            require(response.getheader("Location") == "/v1/" + INVOCATIONS + reply["id"],
                    "invocation location")
        return reply


def check_value(value, player):
    fields(value, playback=player["playback_state"], volume_percent=player["volume_level"],
           muted=player["volume_muted"], grouping="standalone", title="Prelude",
           duration_seconds=180)


def discover(peer):
    while True:
        require(not peer.failed, "inventory RPC")
        rows = items("entities", units="canonical")
        if rows and rows[0]["state"] and rows[0]["availability"]["status"] == "available":
            break
    row, = rows
    fields(row, adapter_id=ADAPTER, adapter_name="Playback", type="hearth.mediaplayer/v1",
           enabled=True)
    check_value(row["state"]["value"], INITIAL)
    return row["id"]


def control(peer, entity, operation, params, method, args, **change):
    path = "entities/" + entity
    body = dict(operation=operation, parameters=params)
    original = request(path)["state"]
    history = items(path + "/state/history")
    peer.expect("players/get", TARGET, peer.player)
    peer.expect("players/cmd/" + method, TARGET | args, None)

    def accepted(key):
        fields(request("commands/" + key), id=key, status="accepted", entity_id=entity, **body)
        fields(request(path), state=original)
        peer.player = updated

    if change:
        updated = peer.player | change
        # Return a stale read first. Only release matching evidence on the next read.
        peer.expect("players/get", TARGET, peer.player)
        peer.expect("players/get", TARGET, updated, before=accepted)
    reply = post(path + "/commands", body)
    key = reply["command_id"]
    peer.complete(key)
    status = "satisfied" if change else "dispatched"
    fields(reply, status=status)
    saved = request("commands/" + key)
    fields(saved, id=key, entity_id=entity, status=status, **body)
    require(saved["accepted_at"] and saved["completed_at"], "command timestamps")
    current = request(path)["state"]
    rows = items(path + "/state/history")
    if not change:
        require(reply == dict(command_id=key, status=status) and not saved.get("outcome_observation_id"),
                "dispatch carried evidence")
        require(current == original and rows == history, "synthetic dispatch observation")
        return
    require(set(reply) == {"command_id", "status", "observation_id", "value"},
            "satisfied Command response")
    obs = reply["observation_id"]
    require(obs and all(r["observation_id"] != obs for r in history), "reused observation")
    fields(saved, outcome_observation_id=obs)
    # Unlike Command and history values, Entity detail pairs each quantity with its unit.
    canonical = reply["value"].copy()
    for name, unit in (("volume_percent", "%"), ("duration_seconds", "s"), ("position_seconds", "s")):
        if name in canonical:
            canonical[name] = {"value": canonical[name], "unit": unit}
    fields(current, observation_id=obs, canonical=canonical)
    evidence, = [r for r in rows if r["observation_id"] == obs]
    fields(evidence, disposition="applied", value=reply["value"])
    check_value(evidence["value"], updated)


def invoke(peer, status, reason=None, **options):
    descriptor = request(FUNCTION)
    fields(descriptor, callable=True, adapter_id=ADAPTER, function_key="play_media")
    args = dict(**TARGET, media_uri=TRACK, queue_mode="play") | options
    body = dict(catalog_revision=descriptor["catalog_revision"], arguments=args)
    reply = post(FUNCTION + "/invocations", body)
    key = reply["id"]
    peer.complete(key)
    fields(reply, adapter_id=ADAPTER, function_key="play_media", status=status, **body)
    require(reply["completed_at"] and request(INVOCATIONS + key) == reply, "saved invocation")
    if reason:
        fields(reply, reason_code=reason)
        require("result" not in reply, "unexpected success result")
    else:
        fields(reply, result=dict(**TARGET, media_uri=TRACK, status="playing",
                                  volume_percent=peer.player["volume_level"]))


def running(key):
    fields(request(INVOCATIONS + key), id=key, status="running", completed_at=None)


def queue(uri=TRACK, active=True, state="playing"):
    return dict(**QUEUE, active=active, state=state, current_item=dict(media_item=dict(uri=uri)))


def playback(peer):
    uri = dict(uri=TRACK)
    play = dict(**QUEUE, media=TRACK, option="play")
    peer.expect(VERIFY, uri, False)
    invoke(peer, "not_executed", "media_unavailable")
    peer.expect(VERIFY, uri, True, size=LIMIT + 1)
    invoke(peer, "not_executed", "media_read_failed")
    for code, outcome, reason in ((403, "failed", "playback_rejected"),
                                  (503, "unknown", "mutation_unconfirmed")):
        peer.expect(VERIFY, uri, True)
        peer.expect("players/get", TARGET, peer.player)
        peer.expect(PLAY, play, None, status=code)
        invoke(peer, outcome, reason)

    peer.expect(VERIFY, uri, True)
    peer.expect("players/get", TARGET, peer.player)
    peer.expect(PLAY, play, None)
    peer.expect("player_queues/get", QUEUE, queue() | dict(queue_id="other"))
    invoke(peer, "unknown", "playback_unconfirmed")

    peer.expect(VERIFY, uri, True, size=LIMIT)
    peer.expect("players/get", TARGET, peer.player)
    peer.expect("players/cmd/volume_set", dict(**TARGET, volume_level=37), None)
    peer.expect("players/get", TARGET, peer.player)
    louder = peer.player | dict(volume_level=37)
    peer.expect("players/get", TARGET, louder, before=running)
    peer.expect(PLAY, play | dict(option="replace"), None)
    playing = louder | dict(playback_state="playing")

    def confirmed(key):
        running(key)
        peer.player = playing

    # Each mismatch must trigger another queue read while the same invocation is running.
    for report, player in (
        (queue(uri=TRACK + "0"), playing),
        (queue(active=False), playing),
        (queue(state="paused"), playing),
        (queue(), playing | dict(active_source="other")),
        (queue(), louder),
        (queue(), playing | dict(volume_level=36)),
    ):
        peer.expect("player_queues/get", QUEUE, report, before=running)
        peer.expect("players/get", TARGET, player)
    peer.expect("player_queues/get", QUEUE, queue(), before=running)
    peer.expect("players/get", TARGET, playing, before=confirmed)
    invoke(peer, "succeeded", queue_mode="replace", volume_percent=37)

    peer.expect(VERIFY, uri, True)
    peer.expect("players/get", TARGET, playing)
    peer.expect(PLAY, play, None)
    peer.expect("player_queues/get", QUEUE, queue())
    peer.expect("players/get", TARGET, playing)
    invoke(peer, "succeeded")


def journey(case):
    require(case == "music", "unexpected case")
    previous = signal.signal(signal.SIGALRM, watchdog)
    signal.alarm(90)
    try:
        with provider(INITIAL) as peer:
            credential("music-token", TOKEN)
            inline(case, "musicassistant", ADAPTER, """\
      server_url: http://music-assistant:8095
      token_file: /case/music-token
""")
            host("START create")
            try:
                wait_ready()
                entity = discover(peer)
                control(peer, entity, "set_playback", dict(state="paused"), "pause", {},
                        playback_state="paused")
                control(peer, entity, "set_volume", dict(percent=24), "volume_set",
                        dict(volume_level=24), volume_level=24)
                control(peer, entity, "set_muted", dict(muted=False), "volume_mute",
                        dict(muted=False), volume_muted=False)
                control(peer, entity, "next_track", {}, "next", {})
                control(peer, entity, "previous_track", {}, "previous", {})
                control(peer, entity, "seek", dict(position_seconds=42), "seek", dict(position=42))
                playback(peer)
            finally:
                host("STOP")
    finally:
        signal.alarm(0)
        signal.signal(signal.SIGALRM, previous)
