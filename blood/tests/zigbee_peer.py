"""Synthetic Zigbee2MQTT 2.13-shaped peer, confined to the packaged fixture."""
from contextlib import contextmanager
import json
from queue import Queue
import socket
import subprocess
from threading import Thread

from providers import CASE, isolated, require


BROKER = "zigbee-broker"
BASE = "zigbee2mqtt"
A, B = "desk-lamp", "hall-lamp"


def _lamp(route, ieee, color):
    features = [dict(type="binary", name="state", property="state", access=7,
                     value_on="ON", value_off="OFF")]
    if color:
        axes = [dict(type="numeric", name=k, property=k, access=7) for k in ("x", "y")]
        features.append(dict(type="composite", name="color_xy", property="color",
                             access=7, features=axes))
    definition = dict(model="TEST", vendor="Fixture", description="Synthetic light",
                      exposes=[dict(type="light", features=features)])
    return dict(ieee_address=ieee, friendly_name=route, description=route, type="Router",
                supported=True, disabled=False, interview_state="SUCCESSFUL",
                endpoints={}, definition=definition)


class Bridge:
    def __init__(self, address):
        self.options = ["-h", address, "-p", "1883", "-V", "mqttv311", "-q", "1"]
        self.events = Queue()

    def publish(self, topic, value, retained=False):
        command = ["mosquitto_pub", *self.options, "-t", topic, "-s"]
        if retained:
            command.append("-r")
        subprocess.run(command, input=json.dumps(value).encode(), check=True, timeout=5,
                       stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)

    def report(self, route, **values):
        self.publish(f"{BASE}/{route}", values)

    def info(self, options):
        config = dict(mqtt=dict(version=4), availability=dict(enabled=True),
                      device_options=options)
        self.publish(f"{BASE}/bridge/info", dict(version="2.13.0", config=config), True)

    def seed(self):
        self.info(dict(optimistic=True))
        self.publish(f"{BASE}/bridge/state", dict(state="online"), True)
        self.publish(f"{BASE}/bridge/devices", [
            _lamp(A, "0x00124B00000000A1", True),
            _lamp(B, "0x00124B00000000B2", False),
        ], True)

    def observe(self, stream):
        for line in stream:
            topic, _, payload = line.partition(" ")
            if topic == f"{BASE}/{A}":
                report = json.loads(payload)
                if "color" in report and "color_mode" in report:
                    self.events.put((topic, payload))
            elif topic.endswith("/set") or topic == "fixture/barrier":
                self.events.put((topic, payload))
        self.events.put(("exit", ""))

    def expect(self, topic, value):
        actual, payload = self.events.get(timeout=5)
        require(actual == topic and json.loads(payload) == value, "MQTT publication order")

    def barrier(self, name):
        # Same ordered subscription as /set. Drain all earlier sends before
        # releasing a held response, even if the reader thread is behind.
        self.publish("fixture/barrier", name)
        self.expect("fixture/barrier", name)


@contextmanager
def _process(command, output, read):
    with subprocess.Popen(command, text=True, **output) as process:
        reader = Thread(target=read, args=(process.stdout or process.stderr,))
        reader.start()
        try:
            yield
            require(process.poll() is None, "MQTT fixture exited")
        finally:
            process.terminate()
            try:
                process.wait(timeout=5)
            except subprocess.TimeoutExpired:
                process.kill()
                process.wait()
                raise
            finally:
                reader.join()


@contextmanager
def bridge():
    isolated([BROKER])
    address, = socket.gethostbyname_ex(BROKER)[2]
    config = CASE / "zigbee.conf"
    config.write_text(f"listener 1883 {address}\nallow_anonymous true\n"
                      "persistence false\nlog_dest stderr\nlog_type all\n")
    ready = Queue()

    def drain(stream):
        for line in stream:
            if "mosquitto version" in line and " running" in line:
                ready.put("ready")
            elif "Sending SUBACK to zigbee-watch" in line:
                ready.put("subscribed")
        ready.put("exit")

    with _process(["mosquitto", "-c", str(config)],
                  dict(stdout=subprocess.DEVNULL, stderr=subprocess.PIPE), drain):
        require(ready.get(timeout=5) == "ready", "broker startup")
        peer = Bridge(address)
        watch = ["mosquitto_sub", *peer.options, "-i", "zigbee-watch", "-t", "#", "-v"]
        with _process(watch, dict(stdout=subprocess.PIPE, stderr=subprocess.DEVNULL),
                      peer.observe):
            require(ready.get(timeout=5) == "subscribed", "watcher subscription")
            peer.barrier("ready")
            peer.seed()
            yield peer
            peer.barrier("stopped")
