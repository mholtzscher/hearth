"""Stock HAP controller for the isolated Linux household fixture."""
import asyncio
from contextlib import asynccontextmanager
import fcntl
from importlib.metadata import version
import logging
import re
import socket

from providers import isolated, require

# The controller may otherwise include setup material in diagnostic output.
logging.disable(logging.CRITICAL)

from aiohomekit.characteristic_cache import CharacteristicCacheMemory
from aiohomekit.controller.ip.controller import IpController
from aiohomekit.controller.ip.discovery import IpDiscovery
from aiohomekit.model.categories import Categories
from aiohomekit.model.feature_flags import FeatureFlags
from aiohomekit.model.status_flags import StatusFlags
from aiohomekit.zeroconf import HAP_TYPE_TCP, HomeKitService
from zeroconf import IPVersion, ServiceStateChange
from zeroconf.asyncio import AsyncServiceBrowser, AsyncServiceInfo, AsyncZeroconf


async def discover(paired):
    isolated(["zwave-server"])
    require(version("aiohomekit") == "4.0.1" and version("zeroconf") == "0.154.1",
            "controller versions")
    with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as sock:
        # Linux SIOCGIFADDR: restrict both multicast membership and queries.
        local = socket.inet_ntoa(fcntl.ioctl(sock, 0x8915, b"eth0".ljust(256, b"\0"))[20:24])
    require(local == socket.gethostbyname("zwave-server"), "unexpected fixture interface")
    address, = socket.gethostbyname_ex("hearthd")[2]
    require(address == local, "unexpected daemon interface")
    names = asyncio.Queue()

    def changed(zeroconf, service_type, name, state_change):
        if state_change != ServiceStateChange.Removed:
            names.put_nowait(name)

    zc = AsyncZeroconf(interfaces=[local], ip_version=IPVersion.V4Only)
    try:
        browser = AsyncServiceBrowser(zc.zeroconf, HAP_TYPE_TCP, handlers=[changed])
        try:
            async with asyncio.timeout(12):
                while True:
                    info = AsyncServiceInfo(HAP_TYPE_TCP, await names.get())
                    if not await info.async_request(zc.zeroconf, 3000):
                        continue
                    txt = info.properties
                    if txt[b"sf"] == (b"0" if paired else b"1"):
                        break
            require(info.port == 21063 and info.parsed_addresses(IPVersion.V4Only) == [address],
                    "wrong advertised endpoint")
            require(txt[b"ci"] == b"2" and txt[b"pv"] == b"1.0" and int(txt[b"c#"]) > 0,
                    "invalid bridge advertisement")
            device = txt[b"id"].decode("ascii").lower()
            require(re.fullmatch(r"(?:[0-9a-f]{2}:){5}[0-9a-f]{2}", device), "bridge ID")
            return HomeKitService(
                name="Fixture", id=device, model=txt[b"md"].decode(),
                feature_flags=FeatureFlags(0),
                status_flags=StatusFlags(0) if paired else StatusFlags.UNPAIRED,
                config_num=int(txt[b"c#"]), state_num=int(txt[b"s#"]),
                category=Categories.BRIDGE, protocol_version=txt[b"pv"].decode("ascii"),
                type=HAP_TYPE_TCP,
                address=address, addresses=[address], port=info.port,
            )
        finally:
            await browser.async_cancel()
    finally:
        await zc.async_close()


@asynccontextmanager
async def closing_handle(handle):
    try:
        yield handle
    finally:
        await handle.close()


async def connect(service, code=None, saved=None):
    controller = IpController(CharacteristicCacheMemory(), None)
    if saved is None:
        async with closing_handle(IpDiscovery(controller, service)) as discovery:
            finish = await discovery.async_start_pairing("fixture")
            return await finish(code)
    require(saved["AccessoryPairingID"].lower() == service.id, "changed bridge identity")
    saved.update(AccessoryIP=service.address, AccessoryIPs=[service.address],
                 AccessoryPort=service.port)
    pairing = controller.load_pairing("fixture", saved)
    require(pairing is not None, "restore pairing")
    return pairing


def _one(rows, code):
    row, = [r for r in rows if r["type"].upper() in
            (code, f"{code:0>8}-0000-1000-8000-0026BB765291")]
    return row


async def inventory(pairing, aid):
    rows = await pairing.list_accessories_and_characteristics()
    require(len(rows) == 2 and {r["aid"] for r in rows} == {1, aid}, "HAP inventory")
    bridge, = [r for r in rows if r["aid"] == 1]
    _one(bridge["services"], "A2")
    accessory, = [r for r in rows if r["aid"] == aid]
    services = accessory["services"]
    info = _one(services, "3E")
    require(_one(info["characteristics"], "23")["value"] == "Hallway Switch", "HAP name")
    keys = []
    for service, code, value in (("49", "25", False), ("89", "73", None)):
        char = _one(_one(services, service)["characteristics"], code)
        require(char["value"] is value and {"pr", "ev"} <= set(char["perms"])
                and ("pw" in char["perms"]) == (code == "25"), "characteristic contract")
        keys.append((aid, char["iid"]))
    require(len(set(keys)) == 2, "duplicate characteristic")
    return keys


async def read(pairing, keys, state):
    switch, button = keys
    values = await pairing.get_characteristics(keys)
    require(set(values) == set(keys) and values[switch]["value"] is state
            and values[button]["value"] is None, "authenticated read")


async def subscriptions(pairing, keys, enabled):
    change = pairing.subscribe if enabled else pairing.unsubscribe
    require(await change(keys) == {}, "subscription rejected")
    ids = ",".join(f"{a}.{i}" for a, i in keys)
    reply = await pairing.connection.get_json(f"/characteristics?id={ids}&ev=1")
    rows = reply["characteristics"]
    require(len(rows) == 2 and {(r["aid"], r["iid"]) for r in rows} == set(keys)
            and all(r.get("status", 0) == 0 and r["ev"] is enabled for r in rows),
            "subscription membership")
