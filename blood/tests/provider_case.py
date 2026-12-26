"""Shared host/fixture registry. Only registered modules may run or report locations."""
from typing import NamedTuple
from urllib.parse import urlsplit


class ProviderCase(NamedTuple):
    origin: str
    module: str
    secondary: tuple = ()

    @property
    def aliases(self):
        return (urlsplit(self.origin).hostname, *self.secondary)


DEFAULT = ("dataservice.accuweather.com", "discord.com")
EXTENDED = ("discord", "whatsapp", "station", "pirate")
CASES = {
    "discord": ProviderCase("https://discord.com", "messaging_journey"),
    "whatsapp": ProviderCase("https://api.whatsapp.com", "messaging_journey"),
    "station": ProviderCase("mqtt://station-broker:1883", "station_journey"),
    "pirate": ProviderCase("https://api.pirateweather.net", "pirate_journey"),
    "music": ProviderCase("http://music-assistant:8095", "music_journey"),
    "levoit": ProviderCase("https://smartapi.vesync.com", "levoit_journey"),
    "august": ProviderCase("https://api-production.august.com", "august_journey",
                           ("ps.pndsn.com",)),
    "zigbee": ProviderCase("mqtt://zigbee-broker:1883", "zigbee_journey"),
    "esphome": ProviderCase("tcp://esphome-device:6053", "esphome_journey"),
    "zwave": ProviderCase("ws://zwave-server:3000", "zwave_journey"),
    "homekit": ProviderCase("ws://zwave-server:3000", "homekit_journey"),
}
MODULES = {"provider_case", "provider_journeys", "providers", "household",
           "messaging_peer", "music_peer", "levoit_peer", "august_peer", "zigbee_peer",
           "zwave_peer", "websocket_peer", "esphome_peer", "homekit_peer"}
MODULES.update(case.module for case in CASES.values())


if __name__ == "__main__":
    names = dict.fromkeys(DEFAULT)
    for case in CASES.values():
        if case.origin.startswith("https://"):
            names.update(dict.fromkeys(case.aliases))
    print("subjectAltName=" + ",".join("DNS:" + name for name in names))
