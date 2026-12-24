# Changelog

## [0.46.0](https://github.com/mholtzscher/hearth/compare/v0.45.0...v0.46.0) (2026-12-24)


### Features

* **automations:** describe door and vibration triggers on the canvas ([#643](https://github.com/mholtzscher/hearth/issues/643)) ([634eecc](https://github.com/mholtzscher/hearth/commit/634eecca9a8869aca251dc3f0b080470144d3e3b))

## [0.45.0](https://github.com/mholtzscher/hearth/compare/v0.44.1...v0.45.0) (2026-12-22)


### ⚠ BREAKING CHANGES

* **automations:** Replace held_state with sequence and omit stage kind and id. Migration 36 converts stored definitions, progress and history.

### Features

* **automations:** use one sequence trigger for sustained readings ([#640](https://github.com/mholtzscher/hearth/issues/640)) ([50c3849](https://github.com/mholtzscher/hearth/commit/50c3849803ad638c56a78cc6ade5c1cb749e7c4d))

## [0.44.1](https://github.com/mholtzscher/hearth/compare/v0.44.0...v0.44.1) (2026-12-20)


### Performance Improvements

* **core,homekit:** cache automations, tune SQLite WAL/read pool, batch prune, and filter HomeKit facts ([#638](https://github.com/mholtzscher/hearth/issues/638)) ([2715a94](https://github.com/mholtzscher/hearth/commit/2715a94e7fcda3723ab8aa0ee0a717ff6e73d46e))

## [0.44.0](https://github.com/mholtzscher/hearth/compare/v0.43.0...v0.44.0) (2026-12-18)


### Features

* **zigbee2mqtt:** Hue gradient scenes and effects ([#634](https://github.com/mholtzscher/hearth/issues/634)) ([24eddfe](https://github.com/mholtzscher/hearth/commit/24eddfee7b55d295be4c4f0d2faaaa87871e8399))


### Bug Fixes

* **entitytypes:** tolerate gamut-adjusted light colors ([#635](https://github.com/mholtzscher/hearth/issues/635)) ([caa1bd6](https://github.com/mholtzscher/hearth/commit/caa1bd639ef557238e2d1049151687f77d4111b3))

## [0.43.0](https://github.com/mholtzscher/hearth/compare/v0.42.0...v0.43.0) (2026-12-18)


### Features

* **automations:** name event triggers by their device ([#630](https://github.com/mholtzscher/hearth/issues/630)) ([e2eac25](https://github.com/mholtzscher/hearth/commit/e2eac2540396ca84569be8042221e455a5853555))
* **zigbee2mqtt:** report battery low and tamper sensors ([#633](https://github.com/mholtzscher/hearth/issues/633)) ([6994ec0](https://github.com/mholtzscher/hearth/commit/6994ec0e3b1d424f638c23f796ca3c87d9ba93f8))
* **zigbee2mqtt:** report contact, water leak and vibration sensors ([#632](https://github.com/mholtzscher/hearth/issues/632)) ([3c31845](https://github.com/mholtzscher/hearth/commit/3c318454edce0afaff19619ea33e323bf838b43a))

## [0.42.0](https://github.com/mholtzscher/hearth/compare/v0.41.0...v0.42.0) (2026-12-17)


### Features

* **automations:** highlight keywords in Choose path labels ([#626](https://github.com/mholtzscher/hearth/issues/626)) ([2dc33fb](https://github.com/mholtzscher/hearth/commit/2dc33fbced0831951757258653c34488314e6e0b))
* **automations:** preview and configure triggers before adding them ([#609](https://github.com/mholtzscher/hearth/issues/609)) ([27fd196](https://github.com/mholtzscher/hearth/commit/27fd196a2641c4c4cb004f47b8994543be34afdb))
* **automations:** show device names first in entity labels ([#629](https://github.com/mholtzscher/hearth/issues/629)) ([304298e](https://github.com/mholtzscher/hearth/commit/304298e6c8b8e75ee5966e6c4e01b8f702939b19))
* **automations:** use the full width of wide screens on an Automation's page ([#624](https://github.com/mholtzscher/hearth/issues/624)) ([817f246](https://github.com/mholtzscher/hearth/commit/817f2461dbde2868b97b310bf6a26561c0e0fe85))


### Bug Fixes

* **automations:** keep the run path visible at splits and joins ([#628](https://github.com/mholtzscher/hearth/issues/628)) ([ad3771a](https://github.com/mholtzscher/hearth/commit/ad3771abad4f06c17f9028df41fc2d3ab3477f01))

## [0.41.0](https://github.com/mholtzscher/hearth/compare/v0.40.0...v0.41.0) (2026-12-17)


### Features

* **automations:** add triggers from the canvas and open settings from the header ([#608](https://github.com/mholtzscher/hearth/issues/608)) ([d4d57ea](https://github.com/mholtzscher/hearth/commit/d4d57ea51933e9bb01d4e43079190257ebe23cf0))
* **automations:** apply Hearth's suggestions to the draft and list changes on Save ([#614](https://github.com/mholtzscher/hearth/issues/614)) ([777fa5a](https://github.com/mholtzscher/hearth/commit/777fa5abae40a56f2bc09fabe4c332e40e488735))
* **automations:** dock Hearth beside the Automation editor ([#615](https://github.com/mholtzscher/hearth/issues/615)) ([f1613e7](https://github.com/mholtzscher/hearth/commit/f1613e79b614052e6d5be2ff3be11b3641228b9b))
* **automations:** edit Automations only on their page ([#616](https://github.com/mholtzscher/hearth/issues/616)) ([abf4881](https://github.com/mholtzscher/hearth/commit/abf48815384f93e5218d407ae0955b6f12623453))
* **automations:** filter saved history and keep Run selection stable ([#611](https://github.com/mholtzscher/hearth/issues/611)) ([667d7e1](https://github.com/mholtzscher/hearth/commit/667d7e1a642f223345a1145aafe1d4df866cb413))
* **automations:** let Hearth suggest ID-targeted changes to an open Automation draft ([#613](https://github.com/mholtzscher/hearth/issues/613)) ([e8c7f5c](https://github.com/mholtzscher/hearth/commit/e8c7f5c5b7ae5cf18a57ac3e4f591b55fc49fdbc))
* **automations:** one On/Off switch, Duplicate, and forms for every step kind ([#617](https://github.com/mholtzscher/hearth/issues/617)) ([85efffe](https://github.com/mholtzscher/hearth/commit/85efffe9a107bd84f67bf056db5fc7b88f89ff67))
* **web:** fill the available height on Automation pages ([#607](https://github.com/mholtzscher/hearth/issues/607)) ([0951d82](https://github.com/mholtzscher/hearth/commit/0951d8279056bd4f0f3166affdaae3d9d8299f92))
* **web:** simplify Hearth status to Ready, Limited, and Unavailable ([#606](https://github.com/mholtzscher/hearth/issues/606)) ([c872906](https://github.com/mholtzscher/hearth/commit/c87290688adb01c8828a44d72392ee81db85c619))


### Bug Fixes

* **conversation:** settle Question cards when the answer is accepted ([#621](https://github.com/mholtzscher/hearth/issues/621)) ([e992930](https://github.com/mholtzscher/hearth/commit/e992930b3814e30875070eefeb4337c85f8cc925))
* **web:** recover outdated dashboards after a deployment ([#604](https://github.com/mholtzscher/hearth/issues/604)) ([131eeba](https://github.com/mholtzscher/hearth/commit/131eeba25a0c2c46e27781e0438de05958b5b705))
* **web:** run agent story tests once instead of through Storybook MCP ([#620](https://github.com/mholtzscher/hearth/issues/620)) ([b349e9b](https://github.com/mholtzscher/hearth/commit/b349e9b06f03a0ad1d33af0b84944cca56da570c))
* **web:** stabilize Storybook CI and remove deleted Automations from the cached list ([#623](https://github.com/mholtzscher/hearth/issues/623)) ([bfe8866](https://github.com/mholtzscher/hearth/commit/bfe8866d828a665497c470cb7b077609258ff29c))

## [0.40.0](https://github.com/mholtzscher/hearth/compare/v0.39.0...v0.40.0) (2026-12-14)


### Features

* **automations:** edit household readings and inspect Run evidence on the flow ([#603](https://github.com/mholtzscher/hearth/issues/603)) ([9cf2555](https://github.com/mholtzscher/hearth/commit/9cf25559719ecf934b422c6b6a682fcf0767451b))
* **automations:** show each trigger and label choices by condition ([#597](https://github.com/mholtzscher/hearth/issues/597)) ([fdc0221](https://github.com/mholtzscher/hearth/commit/fdc02217dcdd1b73794cd381de0f6529b003760c))
* **web:** fit the iPhone Home Screen and recover suspended reads and replies ([#594](https://github.com/mholtzscher/hearth/issues/594)) ([8b7e79c](https://github.com/mholtzscher/hearth/commit/8b7e79c73a58db31a7157bb0533b522bd72f1a22))


### Bug Fixes

* **web:** keep the standalone dashboard steady during touch gestures ([#595](https://github.com/mholtzscher/hearth/issues/595)) ([f8aec16](https://github.com/mholtzscher/hearth/commit/f8aec164696495b9e46af42007d43ecac41b7833))

## [0.39.0](https://github.com/mholtzscher/hearth/compare/v0.38.0...v0.39.0) (2026-12-13)


### Features

* **web:** adopt UI SDK for segments, question options and brightness ([#588](https://github.com/mholtzscher/hearth/issues/588)) ([bacb13a](https://github.com/mholtzscher/hearth/commit/bacb13a3f168c6a8adcf306883a5a46869092e70))
* **web:** isolate Core reads and recover failed routes without losing drafts ([#585](https://github.com/mholtzscher/hearth/issues/585)) ([b0fbeee](https://github.com/mholtzscher/hearth/commit/b0fbeee4fe173252b65c93dff465df38378b333e))
* **web:** migrate the dashboard to UI SDK and remove Radix ([#593](https://github.com/mholtzscher/hearth/issues/593)) ([b25ca79](https://github.com/mholtzscher/hearth/commit/b25ca79f4ff50cd70df4e3d183d0c1099d270af2))


### Bug Fixes

* report the release version instead of a hard-coded 0.1.0 ([#568](https://github.com/mholtzscher/hearth/issues/568)) ([599c33c](https://github.com/mholtzscher/hearth/commit/599c33c6650dad7ce43113a8a22cee1c2228bd36)), closes [#562](https://github.com/mholtzscher/hearth/issues/562)

## [0.38.0](https://github.com/mholtzscher/hearth/compare/v0.37.0...v0.38.0) (2026-12-11)


### Features

* **telemetry:** cut trace volume without losing Runs ([#517](https://github.com/mholtzscher/hearth/issues/517)) ([9d5a089](https://github.com/mholtzscher/hearth/commit/9d5a08979b473c9c7a75a9d73771c81d9c2000d2))
* **telemetry:** export state metrics ([#516](https://github.com/mholtzscher/hearth/issues/516)) ([215bf1c](https://github.com/mholtzscher/hearth/commit/215bf1cdb6a832bba037cb21c01e6f724604d323))
* **telemetry:** export traces and logs to ClickStack ([#513](https://github.com/mholtzscher/hearth/issues/513)) ([6f1404b](https://github.com/mholtzscher/hearth/commit/6f1404b92dc2488295113dd7382742f2cf3daa1d))
* **telemetry:** make exported logs complete and identify the build ([#515](https://github.com/mholtzscher/hearth/issues/515)) ([d942b50](https://github.com/mholtzscher/hearth/commit/d942b502dab9a0720b19518e4c79b1219af96384))
* **telemetry:** trace outcomes and the work that had no spans ([#518](https://github.com/mholtzscher/hearth/issues/518)) ([fbc9d14](https://github.com/mholtzscher/hearth/commit/fbc9d14c62f37a783bb35780eee23e4f359c8436))
* **telemetry:** version ClickStack dashboards, searches, and alerts ([#519](https://github.com/mholtzscher/hearth/issues/519)) ([2aecb51](https://github.com/mholtzscher/hearth/commit/2aecb51ddba0cad7220517eb6716af9b1dfe2a16))

## [0.37.0](https://github.com/mholtzscher/hearth/compare/v0.36.0...v0.37.0) (2026-12-08)


### Features

* **whatsapp:** accept the agent token from the environment ([#494](https://github.com/mholtzscher/hearth/issues/494)) ([b1052df](https://github.com/mholtzscher/hearth/commit/b1052df3757bb525fc6e5b27a84925f5710ec3ea))

## [0.36.0](https://github.com/mholtzscher/hearth/compare/v0.35.0...v0.36.0) (2026-12-08)


### Features

* **adapters:** retire offline adapters ([#484](https://github.com/mholtzscher/hearth/issues/484)) ([1e867c3](https://github.com/mholtzscher/hearth/commit/1e867c3d53e156ef84e182014d9c258af86cecc1))
* **web:** show the Device on Source details ([#486](https://github.com/mholtzscher/hearth/issues/486)) ([eb3e499](https://github.com/mholtzscher/hearth/commit/eb3e4991d5843172a303a77d40dbefb6d8fc56d5))
* **whatsapp:** add personal notification adapter ([#491](https://github.com/mholtzscher/hearth/issues/491)) ([15d7b47](https://github.com/mholtzscher/hearth/commit/15d7b47fea1afdeb59be593cc9876fbbd2d3b25d))


### Bug Fixes

* **hearthd:** retry scheduler ticks that miss the admission deadline ([#488](https://github.com/mholtzscher/hearth/issues/488)) ([176e5f8](https://github.com/mholtzscher/hearth/commit/176e5f89bdaf99c858552c760eb00e8a22fef114))

## [0.35.0](https://github.com/mholtzscher/hearth/compare/v0.34.0...v0.35.0) (2026-12-05)


### Features

* **homekit:** expose air quality sensors ([#477](https://github.com/mholtzscher/hearth/issues/477)) ([8dabf98](https://github.com/mholtzscher/hearth/commit/8dabf98f8726636bc3f71e07b0941bdba3f02f20))
* **homekit:** expose battery levels on every accessory ([#475](https://github.com/mholtzscher/hearth/issues/475)) ([39a3a66](https://github.com/mholtzscher/hearth/commit/39a3a6634151199219a549f3357d30a05ea19bbd))
* **homekit:** expose buttons from Entity Events ([#478](https://github.com/mholtzscher/hearth/issues/478)) ([1e14fc3](https://github.com/mholtzscher/hearth/commit/1e14fc328f40e2f33892ced0680e7170ac05cbb9))
* **homekit:** expose carbon dioxide sensors ([#476](https://github.com/mholtzscher/hearth/issues/476)) ([9fa5fc0](https://github.com/mholtzscher/hearth/commit/9fa5fc0a52fae462c9fc2d54338526f13814e1cb))
* **homekit:** expose light level sensors ([#474](https://github.com/mholtzscher/hearth/issues/474)) ([750fc46](https://github.com/mholtzscher/hearth/commit/750fc4666b6100f5b19659340c10f200d4dfe92c))
* **homekit:** expose RGB color lights ([#472](https://github.com/mholtzscher/hearth/issues/472)) ([f049f51](https://github.com/mholtzscher/hearth/commit/f049f51267cbc85fade157b97d1d7e4918b62de4))
* **homekit:** expose XY color lights ([#473](https://github.com/mholtzscher/hearth/issues/473)) ([a66847e](https://github.com/mholtzscher/hearth/commit/a66847e488e472a44f28ef6b2fff572153fda56e))
* **web:** remove the afterglow ([#481](https://github.com/mholtzscher/hearth/issues/481)) ([908b68d](https://github.com/mholtzscher/hearth/commit/908b68dbc8bec301114d861f532e8787dc5f370e))


### Bug Fixes

* **deps:** bump expr to 1.18.1 and raise the expression budget ([#482](https://github.com/mholtzscher/hearth/issues/482)) ([1e0b71e](https://github.com/mholtzscher/hearth/commit/1e0b71e595fa51d7a407ce563bedcad73f5cb2f9))

## [0.34.0](https://github.com/mholtzscher/hearth/compare/v0.33.0...v0.34.0) (2026-12-03)


### Features

* **agent:** add Fireworks model provider ([#471](https://github.com/mholtzscher/hearth/issues/471)) ([637c780](https://github.com/mholtzscher/hearth/commit/637c780c98310ba8a137779c9f6a7b97b741ceec))
* **entitytypes:** add daily outlooks and publish AccuWeather's allergy outlook ([#466](https://github.com/mholtzscher/hearth/issues/466)) ([fedd95a](https://github.com/mholtzscher/hearth/commit/fedd95a67ec0582ad4e9395081d39fcd73842550))
* **views:** add the Outlook card for daily outlooks ([#467](https://github.com/mholtzscher/hearth/issues/467)) ([bc5adef](https://github.com/mholtzscher/hearth/commit/bc5adef25edbd095efd61e021945bb501be0e43f))

## [0.33.0](https://github.com/mholtzscher/hearth/compare/v0.32.0...v0.33.0) (2026-12-02)


### Features

* **accuweather:** add allergy level adapter ([#461](https://github.com/mholtzscher/hearth/issues/461)) ([1d39d18](https://github.com/mholtzscher/hearth/commit/1d39d18957cecdafeb0fbd1c86c6f1babb46c18a))
* **views:** name reading scales and draw them as gauges ([#464](https://github.com/mholtzscher/hearth/issues/464)) ([3c98856](https://github.com/mholtzscher/hearth/commit/3c98856c1e509984f43cf02d8e9008dbb6d95c28))
* **zwavejs:** publish Central Scene taps as Entity Events ([#465](https://github.com/mholtzscher/hearth/issues/465)) ([a0b8ec9](https://github.com/mholtzscher/hearth/commit/a0b8ec9b698df33b3c0c1a5dbc984228c4c93565))

## [0.32.0](https://github.com/mholtzscher/hearth/compare/v0.31.0...v0.32.0) (2026-12-01)


### Features

* **agent:** let the agent ask the person a Question ([#457](https://github.com/mholtzscher/hearth/issues/457)) ([9c96c10](https://github.com/mholtzscher/hearth/commit/9c96c101dbfee9623d21ff7f35c8e521839a6b12))
* **web:** draw and edit Automations on a React Flow canvas ([#460](https://github.com/mholtzscher/hearth/issues/460)) ([07cee90](https://github.com/mholtzscher/hearth/commit/07cee909437b97ff13096f8d3f0f7dc44337b3d2))

## [0.31.0](https://github.com/mholtzscher/hearth/compare/v0.30.0...v0.31.0) (2026-11-29)


### Features

* **agent:** shorten the system prompt and publish Command parameter schemas ([#450](https://github.com/mholtzscher/hearth/issues/450)) ([d5cf2e5](https://github.com/mholtzscher/hearth/commit/d5cf2e5310ee0dbec594bdf7455095f0c35cb1fe))
* **dashboards:** add step lines, a usual-range comparison, and four chart cards ([#453](https://github.com/mholtzscher/hearth/issues/453)) ([531d237](https://github.com/mholtzscher/hearth/commit/531d23762006102001349bdf0df406ec665e8387))
* **web:** give households an Automation graph, Run history and pages ([#456](https://github.com/mholtzscher/hearth/issues/456)) ([a1b684e](https://github.com/mholtzscher/hearth/commit/a1b684e7386ef0f77a2c7fa8b74f4d7e0f825fce))

## [0.30.0](https://github.com/mholtzscher/hearth/compare/v0.29.0...v0.30.0) (2026-11-26)


### Features

* **devices:** group Devices and Entities with Areas and tags ([#448](https://github.com/mholtzscher/hearth/issues/448)) ([95e816d](https://github.com/mholtzscher/hearth/commit/95e816d488f6e63289f0bea4763523bc4ca22b63))
* **devices:** let the Agent rename Devices and Entities ([#447](https://github.com/mholtzscher/hearth/issues/447)) ([15dbe10](https://github.com/mholtzscher/hearth/commit/15dbe10ac9d1f6266f0f8ce325aa3f3b88f4d861))


### Bug Fixes

* **agent:** ask natural starter questions about real problems ([#445](https://github.com/mholtzscher/hearth/issues/445)) ([1337168](https://github.com/mholtzscher/hearth/commit/13371682b8214d85bb11f49c357f6a61614050fa))

## [0.29.0](https://github.com/mholtzscher/hearth/compare/v0.28.0...v0.29.0) (2026-11-25)


### Features

* **agenteval:** score first-try view presentation ([#439](https://github.com/mholtzscher/hearth/issues/439)) ([6f3f314](https://github.com/mholtzscher/hearth/commit/6f3f3143adbf6a37dcd2a0e6d9bef57c751855c8))
* **agent:** generate starter questions for empty conversations ([#443](https://github.com/mholtzscher/hearth/issues/443)) ([d2274c7](https://github.com/mholtzscher/hearth/commit/d2274c7dbb507f58aa267707af8342af307d99d6))
* **agent:** keep a turn running after its caller disconnects ([#444](https://github.com/mholtzscher/hearth/issues/444)) ([cd07c4a](https://github.com/mholtzscher/hearth/commit/cd07c4a61ba08e531489a78fbaf499e9d8112054))
* **agent:** spell each compose_view key one way and report every problem ([#441](https://github.com/mholtzscher/hearth/issues/441)) ([da57e06](https://github.com/mholtzscher/hearth/commit/da57e06814a59755f64b5bca8f642bf109f95a37))


### Performance Improvements

* **agenteval:** cut per-trial shutdown stalls and request pacing ([#440](https://github.com/mholtzscher/hearth/issues/440)) ([b5f8930](https://github.com/mholtzscher/hearth/commit/b5f8930527bdc15927b542bd384f6ca98155185b))

## [0.28.0](https://github.com/mholtzscher/hearth/compare/v0.27.0...v0.28.0) (2026-11-24)


### ⚠ BREAKING CHANGES

* **agent:** External MCP no longer offers present_view. compose_view is available only to the built-in Agent. Existing Dashboard HTTP operations and saved definitions are unchanged.

### Features

* **adapters:** observe and control Music Assistant speakers ([#414](https://github.com/mholtzscher/hearth/issues/414)) ([09a3f1c](https://github.com/mholtzscher/hearth/commit/09a3f1cef60ab0b85c9b8778f0f1d4b172011416))
* **adapters:** report Music Assistant media and add skip and seek ([#417](https://github.com/mholtzscher/hearth/issues/417)) ([4fd9101](https://github.com/mholtzscher/hearth/commit/4fd91015049a5b17c139abe83e90130982d35e65))
* **agent:** compose dashboards without exposing the renderer graph ([#431](https://github.com/mholtzscher/hearth/issues/431)) ([092459a](https://github.com/mholtzscher/hearth/commit/092459af7d3f5df0484f6f3b29dbafa962026fdb))
* **agenteval:** compare Agent revisions on scripted scenarios ([#432](https://github.com/mholtzscher/hearth/issues/432)) ([1f893e9](https://github.com/mholtzscher/hearth/commit/1f893e997e19d25c82c6d9ce2395ed742d77212b))
* **devices:** serve media player artwork from Core ([#418](https://github.com/mholtzscher/hearth/issues/418)) ([ba4568f](https://github.com/mholtzscher/hearth/commit/ba4568f49974a73cacf502ddc504087b762b3727))
* **web:** add media player dashboard card and tile ([#419](https://github.com/mholtzscher/hearth/issues/419)) ([5acce8c](https://github.com/mholtzscher/hearth/commit/5acce8c74978e5c2b880683a6b63b7719366094a))
* **web:** add shared motion primitives and the Motion design page ([#422](https://github.com/mholtzscher/hearth/issues/422)) ([bd3a52c](https://github.com/mholtzscher/hearth/commit/bd3a52c4ad0b067324dd2176184603f432afb09e))
* **web:** animate the conversation's arrivals, working state, and Copy ([#424](https://github.com/mholtzscher/hearth/issues/424)) ([2e8756d](https://github.com/mholtzscher/hearth/commit/2e8756d184cd29c0c234a0784cfe820105663852))
* **web:** give tiles press feedback and spread on observed selection ([#429](https://github.com/mholtzscher/hearth/issues/429)) ([995efa6](https://github.com/mholtzscher/hearth/commit/995efa624d7d929719b941e9a4bde6083228d073))
* **web:** grow tool activity and show tool progress with motion ([#425](https://github.com/mholtzscher/hearth/issues/425)) ([979b445](https://github.com/mholtzscher/hearth/commit/979b4456937b667692fe4c9166c24423f0ea4e6b))
* **web:** ignite afterglow and roll single-digit observations ([#428](https://github.com/mholtzscher/hearth/issues/428)) ([e41737c](https://github.com/mholtzscher/hearth/commit/e41737c93c7c2fc9baa6df14d4f2ff555545bddc))
* **web:** morph pending presentations into their committed views ([#426](https://github.com/mholtzscher/hearth/issues/426)) ([094513d](https://github.com/mholtzscher/hearth/commit/094513d22cea05877ca0e928423e1132ba34bcca))
* **web:** show pending and rejected command motion ([#430](https://github.com/mholtzscher/hearth/issues/430)) ([4432e3e](https://github.com/mholtzscher/hearth/commit/4432e3e71ce8136027bbaf0f1467207a9acd861e))
* **web:** slide the segmented control selection between segments ([#438](https://github.com/mholtzscher/hearth/issues/438)) ([319eeb9](https://github.com/mholtzscher/hearth/commit/319eeb9c1347ea1b42299689a9e0d421cfc50eca))
* **web:** travel between conversation and canvas and tokenize drawer slides ([#427](https://github.com/mholtzscher/hearth/issues/427)) ([fbcab97](https://github.com/mholtzscher/hearth/commit/fbcab9735e0c487189b3f339c3a0bac56b32b781))


### Bug Fixes

* **web:** wait for the purifier tile to load before watching its height ([#437](https://github.com/mholtzscher/hearth/issues/437)) ([a31f785](https://github.com/mholtzscher/hearth/commit/a31f785054f89d617e6b2808abdc04cd83d5fb22))

## [0.27.0](https://github.com/mholtzscher/hearth/compare/v0.26.0...v0.27.0) (2026-11-20)


### Features

* **homekit:** expose Hearth Devices to Apple Home ([#411](https://github.com/mholtzscher/hearth/issues/411)) ([70d2eff](https://github.com/mholtzscher/hearth/commit/70d2effd9d81577598c18ad423626761361c1e30))
* **web:** add a target-led Thermostat card ([#412](https://github.com/mholtzscher/hearth/issues/412)) ([cd740e3](https://github.com/mholtzscher/hearth/commit/cd740e3294b38c88c8b6f0f3bc254efe45655998))
* **web:** make type tokens carry whole roles on a seven-size scale ([#410](https://github.com/mholtzscher/hearth/issues/410)) ([422276f](https://github.com/mholtzscher/hearth/commit/422276f4b0343788b147b385b90a9c43b0d95d9d))
* **web:** retune status and chart colors to measured palette rules ([#408](https://github.com/mholtzscher/hearth/issues/408)) ([5d69488](https://github.com/mholtzscher/hearth/commit/5d694885d1b67054a4b7a008a7bafd4a79d806d7))


### Bug Fixes

* **web:** align subsection and dialog headings with the type scale ([#407](https://github.com/mholtzscher/hearth/issues/407)) ([f811554](https://github.com/mholtzscher/hearth/commit/f81155411ee3a58ae4569a67bfa7914d078242f8))
* **web:** disable Storybook onboarding ([#402](https://github.com/mholtzscher/hearth/issues/402)) ([48dab2f](https://github.com/mholtzscher/hearth/commit/48dab2fceebd50c6b86d8ee21e15217b40dfc4fb))
* **web:** discover Chromium on PATH on every platform ([#395](https://github.com/mholtzscher/hearth/issues/395)) ([018efed](https://github.com/mholtzscher/hearth/commit/018efed8c0321ad705458afa1075442ce12058d4))
* **web:** halve four-column view grids instead of wrapping one card ([#391](https://github.com/mholtzscher/hearth/issues/391)) ([afa15d8](https://github.com/mholtzscher/hearth/commit/afa15d84c6de4492bd1634a8d5ae5322e27d6491))
* **web:** keep status and dimmed timeline text at 4.5:1 contrast ([#409](https://github.com/mholtzscher/hearth/issues/409)) ([c77675d](https://github.com/mholtzscher/hearth/commit/c77675d3c74faf95304a7f92def32c082cf18333))
* **web:** keep view card heights stable during interaction ([#413](https://github.com/mholtzscher/hearth/issues/413)) ([12cbedf](https://github.com/mholtzscher/hearth/commit/12cbedf7d62f8e8f27237a8595ad9f6a1a6f85e4))
* **web:** polish the dashboard library ([#389](https://github.com/mholtzscher/hearth/issues/389)) ([9bac9c6](https://github.com/mholtzscher/hearth/commit/9bac9c6e20f13a8d8762ad5dfea17e31e99bf217))

## [0.26.0](https://github.com/mholtzscher/hearth/compare/v0.25.0...v0.26.0) (2026-11-16)


### ⚠ BREAKING CHANGES

* **api:** return paired readings by default ([#364](https://github.com/mholtzscher/hearth/issues/364))

### Features

* **api:** return paired readings by default ([#364](https://github.com/mholtzscher/hearth/issues/364)) ([2e108e1](https://github.com/mholtzscher/hearth/commit/2e108e12b6834cd870bb270f64cc45738577bd49))
* **storybook:** cover application workspaces ([#360](https://github.com/mholtzscher/hearth/issues/360)) ([dbc69af](https://github.com/mholtzscher/hearth/commit/dbc69aff3aabdffc7174c44f56b15f534fa916c6))
* **storybook:** generate per-checkout MCP config ([#388](https://github.com/mholtzscher/hearth/issues/388)) ([57d8e65](https://github.com/mholtzscher/hearth/commit/57d8e650ba540da586d288cb206b8a38153e0b3a))
* **storybook:** manage startup and live tailnet previews ([#383](https://github.com/mholtzscher/hearth/issues/383)) ([7bb72d4](https://github.com/mholtzscher/hearth/commit/7bb72d491c3be2551aeb317825631378507349e3))
* **web:** add shared dialog and household popover ([#376](https://github.com/mholtzscher/hearth/issues/376)) ([8f483e4](https://github.com/mholtzscher/hearth/commit/8f483e4939e3ae525192e029b59c1bfc8c93efbd))
* **web:** add shared household notice ([#372](https://github.com/mholtzscher/hearth/issues/372)) ([500be45](https://github.com/mholtzscher/hearth/commit/500be4520297da73c0896a8f2853142a41d9345f))
* **web:** add shared segmented control ([#374](https://github.com/mholtzscher/hearth/issues/374)) ([3efed63](https://github.com/mholtzscher/hearth/commit/3efed632dfa1ee2b72ee7dce4e505d3bf8f4a09c))
* **web:** unify Button treatment and sizes ([#370](https://github.com/mholtzscher/hearth/issues/370)) ([a3d5cfb](https://github.com/mholtzscher/hearth/commit/a3d5cfbdc88fc1905ebe131da833c1bd5b3cc219))
* **web:** unify shared fields and add native select ([#371](https://github.com/mholtzscher/hearth/issues/371)) ([9e5f6d0](https://github.com/mholtzscher/hearth/commit/9e5f6d0d3285b69067741263ef85702d1197b612))
* **web:** unify shared switch treatment ([#373](https://github.com/mholtzscher/hearth/issues/373)) ([38fb412](https://github.com/mholtzscher/hearth/commit/38fb412179c63a15c7ea4abb9709a1b0ebdd93a1))


### Bug Fixes

* **test:** pin Testcontainers reaper recovery ([#375](https://github.com/mholtzscher/hearth/issues/375)) ([ca3d545](https://github.com/mholtzscher/hearth/commit/ca3d5458d756c385516cb70c3c0b6020b947228c))
* **views:** identify unlabeled power tiles by device name ([#387](https://github.com/mholtzscher/hearth/issues/387)) ([134252f](https://github.com/mholtzscher/hearth/commit/134252f64aadea8e791200d00f995fb567144a30))
* **views:** keep weather updates on one observation ([#359](https://github.com/mholtzscher/hearth/issues/359)) ([0ad325f](https://github.com/mholtzscher/hearth/commit/0ad325fbf9f8afd246376487f423a0580079d5eb))

## [0.25.0](https://github.com/mholtzscher/hearth/compare/v0.24.2...v0.25.0) (2026-11-14)


### Features

* **esphome:** support ratgdo garage door controls ([#353](https://github.com/mholtzscher/hearth/issues/353)) ([a6cb875](https://github.com/mholtzscher/hearth/commit/a6cb875f910b4f4b78887b278b6fa64eaf531a7e))
* **esphome:** support thermostat entities and settings ([#354](https://github.com/mholtzscher/hearth/issues/354)) ([3672034](https://github.com/mholtzscher/hearth/commit/3672034e47c6efddf596549c2e7ae185fa5d8224))
* **esphome:** support VOC text, RGB color, and effects ([#349](https://github.com/mholtzscher/hearth/issues/349)) ([e4c9bf1](https://github.com/mholtzscher/hearth/commit/e4c9bf1d919869358f558943182b9975cca969c8))
* **views:** add air purifier cards and quick tiles ([#351](https://github.com/mholtzscher/hearth/issues/351)) ([0e98b7a](https://github.com/mholtzscher/hearth/commit/0e98b7a9eb1a8bbdcdaee95bc117efea33e3b9eb))
* **views:** add compact light color picker ([#352](https://github.com/mholtzscher/hearth/issues/352)) ([38501cf](https://github.com/mholtzscher/hearth/commit/38501cf7333a87821a5d03ccc15a895dced87450))
* **views:** add cover controls and fixed-height quick tiles ([#355](https://github.com/mholtzscher/hearth/issues/355)) ([878b815](https://github.com/mholtzscher/hearth/commit/878b815f0bb97da001fb798a0f6093e81660024e))
* **web:** add agent-first Storybook workflow ([#356](https://github.com/mholtzscher/hearth/issues/356)) ([4c79575](https://github.com/mholtzscher/hearth/commit/4c795757c5b279337ecd0c4c30c9ecaa06b74d26))
* **web:** expand Storybook to controls, editors, and routed pages ([#357](https://github.com/mholtzscher/hearth/issues/357)) ([a357581](https://github.com/mholtzscher/hearth/commit/a35758140b275c6b6125bb9802a75467460692cb))

## [0.24.2](https://github.com/mholtzscher/hearth/compare/v0.24.1...v0.24.2) (2026-11-13)


### Bug Fixes

* **esphome:** report health before startup availability ([#347](https://github.com/mholtzscher/hearth/issues/347)) ([2d28bfe](https://github.com/mholtzscher/hearth/commit/2d28bfeb85064aaadfff50d7130f7a7b1b66a3e5))

## [0.24.1](https://github.com/mholtzscher/hearth/compare/v0.24.0...v0.24.1) (2026-11-13)


### Bug Fixes

* **esphome:** namespace entity external IDs by device ([#345](https://github.com/mholtzscher/hearth/issues/345)) ([3391e76](https://github.com/mholtzscher/hearth/commit/3391e76316f696b23df5e89970d5fc3403c7f329))

## [0.24.0](https://github.com/mholtzscher/hearth/compare/v0.23.0...v0.24.0) (2026-11-13)


### Features

* **august:** add read-only cloud lock monitoring ([#344](https://github.com/mholtzscher/hearth/issues/344)) ([b75678a](https://github.com/mholtzscher/hearth/commit/b75678adf6d943acd41552efacbc03d6d35215a5))
* **esphome:** add native adapter with mDNS discovery ([#341](https://github.com/mholtzscher/hearth/issues/341)) ([144f4de](https://github.com/mholtzscher/hearth/commit/144f4de83e732d65ab3cadfb64224e28c45c5d75))
* **levoit:** add native air purifier adapter ([#342](https://github.com/mholtzscher/hearth/issues/342)) ([ebb1ac2](https://github.com/mholtzscher/hearth/commit/ebb1ac28323bc739555d9b4b09ded8d5d27e8ccd))

## [0.23.0](https://github.com/mholtzscher/hearth/compare/v0.22.0...v0.23.0) (2026-11-12)


### Features

* **agent:** discover deferred MCP tools with Eino search ([#339](https://github.com/mholtzscher/hearth/issues/339)) ([527051f](https://github.com/mholtzscher/hearth/commit/527051f1fb782212095c8023bdda32dbbf62953e))
* **web:** group recent conversations and give phones one navigation drawer ([#337](https://github.com/mholtzscher/hearth/issues/337)) ([00b0ac4](https://github.com/mholtzscher/hearth/commit/00b0ac41dce613812f16edfd3a13ba56fee26168))
* **web:** let the composer's selected view open and close the canvas ([#340](https://github.com/mholtzscher/hearth/issues/340)) ([544068e](https://github.com/mholtzscher/hearth/commit/544068e73230d1b6e498f69af22418230553f95d))
* **web:** widen the sidebar on larger screens ([#334](https://github.com/mholtzscher/hearth/issues/334)) ([ce8c0f7](https://github.com/mholtzscher/hearth/commit/ce8c0f7d1edc8564fe43e01443ee5535ece7e4b1))


### Bug Fixes

* **views:** restore weather conditions, compass, and pressure tendency ([#331](https://github.com/mholtzscher/hearth/issues/331)) ([b2c9be4](https://github.com/mholtzscher/hearth/commit/b2c9be441d0392a02d6113c8407228a64f5e22a3))
* **web:** size conversation and weather cards responsively ([#338](https://github.com/mholtzscher/hearth/issues/338)) ([1969139](https://github.com/mholtzscher/hearth/commit/196913910577da86c2737e847c379debcca7f8e8))

## [0.22.0](https://github.com/mholtzscher/hearth/compare/v0.21.0...v0.22.0) (2026-11-11)


### Features

* **agent:** add OpenAI service tier setting ([#329](https://github.com/mholtzscher/hearth/issues/329)) ([b37a3d0](https://github.com/mholtzscher/hearth/commit/b37a3d0bfa72bc1a0ee5e5bfe2252f08f45eb2c4))

## [0.21.0](https://github.com/mholtzscher/hearth/compare/v0.20.0...v0.21.0) (2026-11-11)


### ⚠ BREAKING CHANGES

* **devices:** return household quantities with read metadata ([#323](https://github.com/mholtzscher/hearth/issues/323))

### Features

* **agent:** retain and diagnose provider cache usage ([#326](https://github.com/mholtzscher/hearth/issues/326)) ([d366055](https://github.com/mholtzscher/hearth/commit/d36605529f82545830f1f2688ef8778610c01ccc))
* **devices:** return household quantities with read metadata ([#323](https://github.com/mholtzscher/hearth/issues/323)) ([e73e249](https://github.com/mholtzscher/hearth/commit/e73e249d15feb47bee2a04e07fb08369777ab10b))
* **pirateweather:** add current conditions and forecast adapter ([#321](https://github.com/mholtzscher/hearth/issues/321)) ([80d57e5](https://github.com/mholtzscher/hearth/commit/80d57e5db4c7bb101a2e48245a83a632eeba16ba))
* **pirateweather:** persist forecasts as Entities and add a Forecast card ([#322](https://github.com/mholtzscher/hearth/issues/322)) ([ac8aadf](https://github.com/mholtzscher/hearth/commit/ac8aadf47ce6777a3226c73a09ced1f2bd8ba1e8))
* record yes/no and text State changes and add timeline and week pattern cards ([#317](https://github.com/mholtzscher/hearth/issues/317)) ([6ff79b1](https://github.com/mholtzscher/hearth/commit/6ff79b145d0d8c68aa0ea00267432b7b93673612))
* **simulator:** add cycling weather wind direction ([#325](https://github.com/mholtzscher/hearth/issues/325)) ([650e460](https://github.com/mholtzscher/hearth/commit/650e460d8fc762f533d21bb8193827807e7d7f2a))
* **views:** add toggle tiles and toggle lists ([#319](https://github.com/mholtzscher/hearth/issues/319)) ([e8cc97f](https://github.com/mholtzscher/hearth/commit/e8cc97f0d54dbe0738b813d8c1b6f6037d1ddd8a))
* **views:** add weather cards for outdoor conditions, rain, wind, and pressure ([#320](https://github.com/mholtzscher/hearth/issues/320)) ([710db18](https://github.com/mholtzscher/hearth/commit/710db18f015251ff539d97b26cd46d93ef0ecc87))
* **views:** drop the now marker from charts and trends ([#316](https://github.com/mholtzscher/hearth/issues/316)) ([41685d1](https://github.com/mholtzscher/hearth/commit/41685d175e84abce05d844194f5ab4bc34163c87))
* **views:** fade the afterglow over ten seconds ([#324](https://github.com/mholtzscher/hearth/issues/324)) ([4335ef0](https://github.com/mholtzscher/hearth/commit/4335ef0658a955c6f85270b9ba77c96faa56fd4e))


### Performance Improvements

* **web:** render committed agent replies before history reload ([#327](https://github.com/mholtzscher/hearth/issues/327)) ([413fe28](https://github.com/mholtzscher/hearth/commit/413fe28abc6861188c11b4b446c7e7b2f6c3a809))

## [0.20.0](https://github.com/mholtzscher/hearth/compare/v0.19.0...v0.20.0) (2026-11-08)


### ⚠ BREAKING CHANGES

* **devices:** replace expression history with exact minute rollups ([#315](https://github.com/mholtzscher/hearth/issues/315))

### Features

* **devices:** replace expression history with exact minute rollups ([#315](https://github.com/mholtzscher/hearth/issues/315)) ([137e18c](https://github.com/mholtzscher/hearth/commit/137e18c42e517075917a5639ae81d110bfa5d9cd))


### Bug Fixes

* **agent:** name view rejection rules and retry transient model failures ([#312](https://github.com/mholtzscher/hearth/issues/312)) ([0c0f976](https://github.com/mholtzscher/hearth/commit/0c0f97695cde661a68e5198b9641d60d2e165580))
* **agent:** support visual-only replies without tool preambles ([#310](https://github.com/mholtzscher/hearth/issues/310)) ([997e529](https://github.com/mholtzscher/hearth/commit/997e529934745bd830f40737974c8c0507c8be3f))
* **devices:** chart long history ranges without hitting query limits ([#313](https://github.com/mholtzscher/hearth/issues/313)) ([aaa9cb2](https://github.com/mholtzscher/hearth/commit/aaa9cb20f9e69c5335b032b259c990bb5517ce9b))

## [0.19.0](https://github.com/mholtzscher/hearth/compare/v0.18.0...v0.19.0) (2026-11-07)


### Features

* **agent:** adopt ADK skills and Responses API ([#278](https://github.com/mholtzscher/hearth/issues/278)) ([2fe7b7e](https://github.com/mholtzscher/hearth/commit/2fe7b7ea1092df19b07694213708726a6a52c287))
* **agent:** show a view's place while Hearth writes it ([#294](https://github.com/mholtzscher/hearth/issues/294)) ([2e20a57](https://github.com/mholtzscher/hearth/commit/2e20a579ee5a57ce273edf7ff5963b0d68380582))
* **agent:** support OpenCode Go with DeepSeek V4.1 Flash ([#298](https://github.com/mholtzscher/hearth/issues/298)) ([2fe3faa](https://github.com/mholtzscher/hearth/commit/2fe3faaff91673f76920b49ff25a428ec3bdea09))
* **dashboards:** add agent-first live views and saved dashboards ([#281](https://github.com/mholtzscher/hearth/issues/281)) ([66afaf1](https://github.com/mholtzscher/hearth/commit/66afaf11903454b5fca4ae63c621fa7362d97684))
* **devices:** add expression-based history queries ([#282](https://github.com/mholtzscher/hearth/issues/282)) ([3bb1b2b](https://github.com/mholtzscher/hearth/commit/3bb1b2b9691e517c0363ad88352572ff9097ea7c))
* **simulator:** expand default dashboard testing catalog ([#303](https://github.com/mholtzscher/hearth/issues/303)) ([f47216c](https://github.com/mholtzscher/hearth/commit/f47216c7ded1ad6dc309e575b29b190b6aca8021))
* **web:** adapt Home layout to the open view ([#286](https://github.com/mholtzscher/hearth/issues/286)) ([a0f135f](https://github.com/mholtzscher/hearth/commit/a0f135fd7695d62c17b0990909a320ec335d71ac))
* **web:** add Automation cards and authoring ([#306](https://github.com/mholtzscher/hearth/issues/306)) ([7e02fdc](https://github.com/mholtzscher/hearth/commit/7e02fdc4e466b46f64fe418a93dcd6e2f0e5b2dc))
* **web:** add power and brightness controls to light cards ([#305](https://github.com/mholtzscher/hearth/issues/305)) ([908258d](https://github.com/mholtzscher/hearth/commit/908258d922b11854b4cb3b68c0b721ca1c37f429))
* **web:** add state, list, range, trend, and device dashboard cards ([#302](https://github.com/mholtzscher/hearth/issues/302)) ([d0dfafa](https://github.com/mholtzscher/hearth/commit/d0dfafaf99d1a0cde2cead54afdd578cc2d29483))
* **web:** adopt the Afterglow color system ([#290](https://github.com/mholtzscher/hearth/issues/290)) ([8b243f0](https://github.com/mholtzscher/hearth/commit/8b243f000c90cb29147ccb28a8613c5a74992946))
* **web:** compact card recency and move Source into overlays ([#304](https://github.com/mholtzscher/hearth/issues/304)) ([93652b5](https://github.com/mholtzscher/hearth/commit/93652b539e39af30c801ccae1b13e650a6ed7c26))
* **web:** give every view card one frame and one state table ([#300](https://github.com/mholtzscher/hearth/issues/300)) ([5d208f2](https://github.com/mholtzscher/hearth/commit/5d208f2a9f65b1552295d787c34f2cfa8965d424))
* **web:** give views more of the screen ([#301](https://github.com/mholtzscher/hearth/issues/301)) ([1b026d3](https://github.com/mholtzscher/hearth/commit/1b026d387533048b8efe90db1261dd0c94575585))
* **web:** refine Home workspace usability ([#285](https://github.com/mholtzscher/hearth/issues/285)) ([59d93b8](https://github.com/mholtzscher/hearth/commit/59d93b80c39abc951629ee54acf81e5a255ba5b3))


### Bug Fixes

* **agent:** show saved Automations as conversation cards ([#307](https://github.com/mholtzscher/hearth/issues/307)) ([c882f83](https://github.com/mholtzscher/hearth/commit/c882f83521e34a6b9faec0fa6ad3f52ff9640ec4))
* **agent:** stop restating presented card readings in text ([#309](https://github.com/mholtzscher/hearth/issues/309)) ([adb53e0](https://github.com/mholtzscher/hearth/commit/adb53e0a6113796db58d45dae467395e115ff959))
* **ci:** keep scale tests on demand and repair build failures ([#297](https://github.com/mholtzscher/hearth/issues/297)) ([d04f93a](https://github.com/mholtzscher/hearth/commit/d04f93ad3a08a0cb092867f79fe9a4475b1f34e1))
* **web:** align conversation replies on one shared layout ([#291](https://github.com/mholtzscher/hearth/issues/291)) ([704fa16](https://github.com/mholtzscher/hearth/commit/704fa162bd432efc19ba9faa4f38f87ec3aa5c99))
* **web:** keep conversation turns alive across navigation ([#296](https://github.com/mholtzscher/hearth/issues/296)) ([a5b888b](https://github.com/mholtzscher/hearth/commit/a5b888ba85e3b31f58a1f7f0d8d3a5dc7a792999))
* **web:** keep the conversation still while view cards load ([#299](https://github.com/mholtzscher/hearth/issues/299)) ([fc97d16](https://github.com/mholtzscher/hearth/commit/fc97d169fa1e09c8e255c9657b2a1866e181c764))
* **web:** make Automation card Steps readable ([#308](https://github.com/mholtzscher/hearth/issues/308)) ([4e078e5](https://github.com/mholtzscher/hearth/commit/4e078e5179b635d74de352b0e21c2570aea5f7d4))


### Performance Improvements

* **db:** add scale suite and optimize conversation summaries ([#287](https://github.com/mholtzscher/hearth/issues/287)) ([e63aa98](https://github.com/mholtzscher/hearth/commit/e63aa9814e26dd44c4ac6ea695d8629d54da9527))
* **test:** bound CI caches and reuse migration fixtures ([#288](https://github.com/mholtzscher/hearth/issues/288)) ([8c570d0](https://github.com/mholtzscher/hearth/commit/8c570d03624d762eb37e9dc6e1d92b14abc4f7f4))

## [0.18.0](https://github.com/mholtzscher/hearth/compare/v0.17.0...v0.18.0) (2026-11-01)


### Features

* **automations:** add reusable sequences with SubAutomation Steps ([#275](https://github.com/mholtzscher/hearth/issues/275)) ([4f7c33a](https://github.com/mholtzscher/hearth/commit/4f7c33a1061cf4868d491a21fe4748c0363f858a))
* **mcp:** standardize exact typed tool registration ([#272](https://github.com/mholtzscher/hearth/issues/272)) ([c2c07dd](https://github.com/mholtzscher/hearth/commit/c2c07dd5925f249f9f8b8290eb9447fb6518b943))

## [0.17.0](https://github.com/mholtzscher/hearth/compare/v0.16.0...v0.17.0) (2026-10-30)


### ⚠ BREAKING CHANGES

* **automations:** unify durable Step execution history ([#225](https://github.com/mholtzscher/hearth/issues/225))

### Features

* **adapters:** add stable function contracts and reserved invocations ([eda67e3](https://github.com/mholtzscher/hearth/commit/eda67e3c38c592253005350871fed7fcf6cf080e))
* **adapters:** separate protocol contracts and compact Function receipts ([10560fa](https://github.com/mholtzscher/hearth/commit/10560fa965f8f567da3f808154100ab1390c9bfc))
* **agent:** use environment-only model credentials ([a1016a6](https://github.com/mholtzscher/hearth/commit/a1016a64c196542a98f398dae4c6341f15dc1079))
* **automations:** add expression value flow to unified executions ([#226](https://github.com/mholtzscher/hearth/issues/226)) ([623d6b7](https://github.com/mholtzscher/hearth/commit/623d6b7d41bde5362e6b50284d2a351a40d7f1b9))
* **automations:** execute Function Steps with retained evidence ([a9a4dd1](https://github.com/mholtzscher/hearth/commit/a9a4dd19dfa57f8f6274cd257b9fcda889a7f397))
* **automations:** own protocol projections and canonical MCP evidence ([2d09bc8](https://github.com/mholtzscher/hearth/commit/2d09bc82e4166c35e51da9590b92389d0606e02d))
* **automations:** persist reserved Function execution evidence ([a3b37f4](https://github.com/mholtzscher/hearth/commit/a3b37f470e444e6e366e2e81e4da381d6b9dd5f2))
* **automations:** unify durable Step execution history ([#225](https://github.com/mholtzscher/hearth/issues/225)) ([01af195](https://github.com/mholtzscher/hearth/commit/01af195230087bd752ca27fef6228d438c6a2b3c))
* **devices:** separate protocol projections and exact Command receipts ([7df8e9c](https://github.com/mholtzscher/hearth/commit/7df8e9c14802e1cc41b14d8eead04aa7c4d84b11))
* **http:** diagnose unexpected failures at their response owners ([#255](https://github.com/mholtzscher/hearth/issues/255)) ([3166523](https://github.com/mholtzscher/hearth/commit/3166523c25c17f6c3cf0d113f2098b7c3dfd62c3))
* **mcp:** remove resource catalogs and shared resource machinery ([6ada2ce](https://github.com/mholtzscher/hearth/commit/6ada2ceac372e2a208f750071885379b2bd5a3a9))
* **notifications:** separate HTTP and MCP contracts and receipts ([c5773d3](https://github.com/mholtzscher/hearth/commit/c5773d36561826825c5537a373c4df9b30821ba5))
* **web:** display Automation Function definitions and execution evidence ([527e04e](https://github.com/mholtzscher/hearth/commit/527e04e6c38b8c94bd3adf14dadd646ec6bbd221))


### Bug Fixes

* **adapters:** bound reserved Function contract lookup ([99c4f2e](https://github.com/mholtzscher/hearth/commit/99c4f2ed73e35b316c00ad5e998f7f1b0d2f8c9c))
* **agent:** preserve turn failure origins ([#253](https://github.com/mholtzscher/hearth/issues/253)) ([be8afde](https://github.com/mholtzscher/hearth/commit/be8afde9079552bb6348654751907f2a9c92cd18))
* **automations:** apply error classification standards ([#228](https://github.com/mholtzscher/hearth/issues/228)) ([893cb25](https://github.com/mholtzscher/hearth/commit/893cb254a90ce9191a49dd533012b5f8001dc21b))
* **automations:** classify stored corruption as internal failure ([#247](https://github.com/mholtzscher/hearth/issues/247)) ([e13d3d9](https://github.com/mholtzscher/hearth/commit/e13d3d9422d828e4f3d24001aedc08f12385874c))
* **automations:** enforce canonical evidence bounds and localize operations ([f357f25](https://github.com/mholtzscher/hearth/commit/f357f252a8afc35e4b6d9f0f891e6b18352aa160))
* **automations:** enforce shared Run evidence lifecycle invariants ([931accb](https://github.com/mholtzscher/hearth/commit/931accba7a27e0dea64925516c9242254cfa703a))
* **automations:** order Function reservations with shutdown ([874edaa](https://github.com/mholtzscher/hearth/commit/874edaa53b3f1e84b0edae5027cc4e2c4c4325fd))
* **automations:** preserve Function reference details in MCP errors ([1a5e80e](https://github.com/mholtzscher/hearth/commit/1a5e80e4c0c42ecd13c0fc5d822306551b2a2824))
* **automations:** preserve maximum-size definitions during upgrade ([50780c5](https://github.com/mholtzscher/hearth/commit/50780c5bbecbcc7c812016cc178e60bdb5ac67d8))
* **automations:** retain primary transaction failure after rollback faults ([#262](https://github.com/mholtzscher/hearth/issues/262)) ([c603e0f](https://github.com/mholtzscher/hearth/commit/c603e0f2c0bc6bdb03f4a4e8b5a7f53de368e89b))
* **automations:** retain safe definition diagnostic context ([#260](https://github.com/mholtzscher/hearth/issues/260)) ([0d5b6a7](https://github.com/mholtzscher/hearth/commit/0d5b6a7837a90801983c2413eed649b97740f70c))
* **automations:** separate Function save failures from runtime admission ([#263](https://github.com/mholtzscher/hearth/issues/263)) ([e568845](https://github.com/mholtzscher/hearth/commit/e568845fffe92dcad1ef9a0cf3a6c26f25b5b859))
* **ci:** support golangci-lint 2.15.0 ([#193](https://github.com/mholtzscher/hearth/issues/193)) ([4cf63e7](https://github.com/mholtzscher/hearth/commit/4cf63e7e2e1f301acbfa0161b2193a980dcd77d2))
* **discord:** constrain send_message destination to configured keys ([#191](https://github.com/mholtzscher/hearth/issues/191)) ([31a6a82](https://github.com/mholtzscher/hearth/commit/31a6a82e4e6316df16543ef2bd6f661822b780a4))
* **errors:** distinguish owned cancellation from faults ([#254](https://github.com/mholtzscher/hearth/issues/254)) ([57dc16a](https://github.com/mholtzscher/hearth/commit/57dc16a3d7720e2ae99a22546deca3ac95463bd7))
* **errors:** separate server preconditions from invalid input ([#249](https://github.com/mholtzscher/hearth/issues/249)) ([3bccfc2](https://github.com/mholtzscher/hearth/commit/3bccfc2b14c2732b943cc75253fb9e7294999ecb))
* **functions:** allow regressed diagnostic timestamps ([58d8aca](https://github.com/mholtzscher/hearth/commit/58d8aca3970f2f32d94399eb3435d0c49b600eed))
* **http:** align error publication with reachable responses ([#256](https://github.com/mholtzscher/hearth/issues/256)) ([4eb6dfe](https://github.com/mholtzscher/hearth/commit/4eb6dfec17a1e94608fefcad3feaf0777352f96d))
* **mcp:** preserve field codes on null filter rejection ([#258](https://github.com/mholtzscher/hearth/issues/258)) ([d691f8d](https://github.com/mholtzscher/hearth/commit/d691f8d65b97800a5ef91939818ddeb01b751384))
* **nats:** retain safe failure event and stage metadata ([#257](https://github.com/mholtzscher/hearth/issues/257)) ([04f57c6](https://github.com/mholtzscher/hearth/commit/04f57c6474a3a666f2446a024823cdfaf9d8d6a9))
* **notifications:** reject conflicting terminal completions ([#264](https://github.com/mholtzscher/hearth/issues/264)) ([4fa7223](https://github.com/mholtzscher/hearth/commit/4fa72234cfd0353357a66b6aa4e2402b8d7770e4))
* **release:** keep breaking changes on pre-major versions ([5ff5ca6](https://github.com/mholtzscher/hearth/commit/5ff5ca6cc790e332a3c080f423a7eddf8ccaeef9))
* **sqlite:** align mappings and reject corrupt retained evidence ([#252](https://github.com/mholtzscher/hearth/issues/252)) ([cf93586](https://github.com/mholtzscher/hearth/commit/cf9358627a97d9f0d50917e28968153b09ef6e50))
* **sqlite:** canonicalize timestamp writes for development cutover ([#251](https://github.com/mholtzscher/hearth/issues/251)) ([3270ca8](https://github.com/mholtzscher/hearth/commit/3270ca88caa312bf57808bf68e9ee426211042b0))
* **web:** preserve exact Automation Function argument JSON ([9d9b552](https://github.com/mholtzscher/hearth/commit/9d9b552a9fbe579220e6c18a48ee3864ddaa65f0))


### Performance Improvements

* **automations:** index pruning and seek history cursors ([#221](https://github.com/mholtzscher/hearth/issues/221)) ([10f85e4](https://github.com/mholtzscher/hearth/commit/10f85e41abb5b994f3743ef8355ce4fcf77b4c35))
* **automations:** project history summary columns ([#223](https://github.com/mholtzscher/hearth/issues/223)) ([ba47f29](https://github.com/mholtzscher/hearth/commit/ba47f29971ec75279f67055788f204dbd5392b97))
* **automations:** share immutable definition revisions ([#224](https://github.com/mholtzscher/hearth/issues/224)) ([a6fa9af](https://github.com/mholtzscher/hearth/commit/a6fa9af421f4fd1cc4f784602c4bbf3be58d39f0))

## [0.16.0](https://github.com/mholtzscher/hearth/compare/v0.15.1...v0.16.0) (2026-10-20)


### Features

* **adapters:** add bounded Adapter Functions and Zigbee2MQTT refresh ([#186](https://github.com/mholtzscher/hearth/issues/186)) ([94fea5f](https://github.com/mholtzscher/hearth/commit/94fea5f38d0032eb106c71db665746888521346b))
* **adapters:** project adapter health durably into Devices ([1fa4685](https://github.com/mholtzscher/hearth/commit/1fa46855d487f3c6983464904a599c5723485669))
* **discord:** add send_message adapter function ([#187](https://github.com/mholtzscher/hearth/issues/187)) ([256fabb](https://github.com/mholtzscher/hearth/commit/256fabbefd00ba0a285c5ab52e751f2a39c0da39))
* **outbox:** consolidate durable relay delivery ([#185](https://github.com/mholtzscher/hearth/issues/185)) ([dc72642](https://github.com/mholtzscher/hearth/commit/dc72642eb3d3b1bb87cc506faecab81789745df1))
* **simulator:** add scripted adapter functions ([#190](https://github.com/mholtzscher/hearth/issues/190)) ([c6182d3](https://github.com/mholtzscher/hearth/commit/c6182d3d3cfb3100ebd236c2f0a9725de2868c8b))


### Bug Fixes

* **agent:** recover from rejected tool calls ([#178](https://github.com/mholtzscher/hearth/issues/178)) ([a6335a3](https://github.com/mholtzscher/hearth/commit/a6335a3c279a09fc1c23d1e800d3ee361d337b41))

## [0.15.1](https://github.com/mholtzscher/hearth/compare/v0.15.0...v0.15.1) (2026-10-13)


### Bug Fixes

* **automations:** migrate legacy command step kinds ([#176](https://github.com/mholtzscher/hearth/issues/176)) ([7651262](https://github.com/mholtzscher/hearth/commit/7651262c42142425115f7bfc7b21d203370e4c96))

## [0.15.0](https://github.com/mholtzscher/hearth/compare/v0.14.0...v0.15.0) (2026-10-13)


### Features

* add Discord notification companion ([#172](https://github.com/mholtzscher/hearth/issues/172)) ([85d0743](https://github.com/mholtzscher/hearth/commit/85d07438b2a3b17850d7a04d22f715053657389a))
* add durable core notifications and adapter destinations ([#171](https://github.com/mholtzscher/hearth/issues/171)) ([5f48947](https://github.com/mholtzscher/hearth/commit/5f489477298936d4a27943c985d7a304b0b58d03))
* Add household cron automation triggers without replay ([#158](https://github.com/mholtzscher/hearth/issues/158)) ([32bec11](https://github.com/mholtzscher/hearth/commit/32bec1108546f3954386d08a776e096c4dee8aee))
* **automations:** add interruptible delay steps with durable history ([#164](https://github.com/mholtzscher/hearth/issues/164)) ([725e469](https://github.com/mholtzscher/hearth/commit/725e46967bf2171e2f1c9bd63689a13c87fb62e4))
* **automations:** add nested branching and durable decision history ([#162](https://github.com/mholtzscher/hearth/issues/162)) ([3af0bb4](https://github.com/mholtzscher/hearth/commit/3af0bb48bd18b2ceb1de1d97f7470b80133b7961))
* **devices:** support name overrides with json merge patch ([#153](https://github.com/mholtzscher/hearth/issues/153)) ([d40eeae](https://github.com/mholtzscher/hearth/commit/d40eeae1f865e1b7b46b6cec203bf0b5c9a3ce2b))

## [0.14.0](https://github.com/mholtzscher/hearth/compare/v0.13.0...v0.14.0) (2026-09-29)


### Features

* **skills:** add show-complexity skill ([0a9ebac](https://github.com/mholtzscher/hearth/commit/0a9ebac3f257f8e7f1cea216e862a77bc29470a5))
* **skills:** add test-audit skill with campaign workflow ([c57c357](https://github.com/mholtzscher/hearth/commit/c57c357b1b2e8988b6d06dbff458558cf215dd48))
* **zwave:** add Z-Wave JS adapter ([#113](https://github.com/mholtzscher/hearth/issues/113)) ([d07b9c8](https://github.com/mholtzscher/hearth/commit/d07b9c851798929689b9b553b884dc1f34ace2f9))

## [0.13.0](https://github.com/mholtzscher/hearth/compare/v0.12.0...v0.13.0) (2026-09-28)


### Features

* **automations:** implement held-state triggers ([#136](https://github.com/mholtzscher/hearth/issues/136)) ([5bc7f2b](https://github.com/mholtzscher/hearth/commit/5bc7f2b7b7f849af322e534bc9eb0eb417507f01))
* configure hearthd through CLI, environment, and YAML ([#140](https://github.com/mholtzscher/hearth/issues/140)) ([7fa4395](https://github.com/mholtzscher/hearth/commit/7fa4395123bed86f4480332c9e47938050f315a3))
* **simulator:** support multiple adapters per config ([#137](https://github.com/mholtzscher/hearth/issues/137)) ([1c9505d](https://github.com/mholtzscher/hearth/commit/1c9505d4a0f62eed2d1aa0d4800a421399a135d7))


### Bug Fixes

* **automations:** reject malformed observation fact values ([#150](https://github.com/mholtzscher/hearth/issues/150)) ([d571233](https://github.com/mholtzscher/hearth/commit/d57123305e1de0a6a70c440ff7d383e7ccc9c684))
* **automations:** validate observation pointers ([#131](https://github.com/mholtzscher/hearth/issues/131)) ([1a2a6b0](https://github.com/mholtzscher/hearth/commit/1a2a6b0aa7c4d35fd6c7c40458ac87d904870b72))


### Performance Improvements

* **format:** replace goimports with gci ([#149](https://github.com/mholtzscher/hearth/issues/149)) ([73d4015](https://github.com/mholtzscher/hearth/commit/73d401549a759c808afe0ebcf7d9ebc6859a59be))
* **test:** reduce suite overhead and cache embedded schemas ([#148](https://github.com/mholtzscher/hearth/issues/148)) ([2dbe0e5](https://github.com/mholtzscher/hearth/commit/2dbe0e595c724e9d22ed399c7b9dad7d16cf1546))

## [0.12.0](https://github.com/mholtzscher/hearth/compare/v0.11.0...v0.12.0) (2026-09-21)


### Features

* **agent:** promote household agent to core module ([#128](https://github.com/mholtzscher/hearth/issues/128)) ([e4405bd](https://github.com/mholtzscher/hearth/commit/e4405bd1b7fa3bd21e6b7e4d7d6b93eb5085546a))

## [0.11.0](https://github.com/mholtzscher/hearth/compare/v0.10.0...v0.11.0) (2026-09-17)


### Features

* **commands:** add household history and rework commands tab ([#122](https://github.com/mholtzscher/hearth/issues/122)) ([1598cdd](https://github.com/mholtzscher/hearth/commit/1598cddda86645dbd17e4692bd5cd64adf06e530))
* **web:** make devices the default landing tab ([#125](https://github.com/mholtzscher/hearth/issues/125)) ([dc4d0d0](https://github.com/mholtzscher/hearth/commit/dc4d0d0bef9196498a77c1253dc56b18f9aaa704))


### Bug Fixes

* **zigbee2mqtt:** accept any single-level MQTT friendly name ([#123](https://github.com/mholtzscher/hearth/issues/123)) ([4556f56](https://github.com/mholtzscher/hearth/commit/4556f56a23646aa22d13c7d646cc061cc06db2be))

## [0.10.0](https://github.com/mholtzscher/hearth/compare/v0.9.0...v0.10.0) (2026-09-17)


### Features

* **automations:** evaluate conditions from state snapshots ([#119](https://github.com/mholtzscher/hearth/issues/119)) ([d6933b2](https://github.com/mholtzscher/hearth/commit/d6933b210b40880314dbb840ea7f813a650f22d1))
* **simulator:** add scripted validation harness and publication ids ([#120](https://github.com/mholtzscher/hearth/issues/120)) ([7928a4e](https://github.com/mholtzscher/hearth/commit/7928a4ed82a0c72cf1d40b9f812f82b31ce8b4dd))
* **web:** add automations dashboard ([#117](https://github.com/mholtzscher/hearth/issues/117)) ([7e30017](https://github.com/mholtzscher/hearth/commit/7e300179f3555c3bd172b37b5c5c2b8ee8039b18))


### Bug Fixes

* **config:** report validation reasons and pre-validate devices ([#121](https://github.com/mholtzscher/hearth/issues/121)) ([ec19ed1](https://github.com/mholtzscher/hearth/commit/ec19ed154bc1728959024366b3192e4f77677d15))
* **devices:** extend stale-runtime fencing test timeout to 30s ([18aac9a](https://github.com/mholtzscher/hearth/commit/18aac9a75dd0a1d81e55e3639e0fb03ea18e3ad5))

## [0.9.0](https://github.com/mholtzscher/hearth/compare/v0.8.1...v0.9.0) (2026-09-15)


### Features

* **automations:** drive commands from device facts ([#106](https://github.com/mholtzscher/hearth/issues/106)) ([4205275](https://github.com/mholtzscher/hearth/commit/42052750fab10c3e7a5d6d7bf5cf968a82246b2f))


### Bug Fixes

* **web:** paginate device facts enrichment ([#104](https://github.com/mholtzscher/hearth/issues/104)) ([5b47096](https://github.com/mholtzscher/hearth/commit/5b4709659b8d325e1cc82c94dd89d97d4bc733f0))

## [0.8.1](https://github.com/mholtzscher/hearth/compare/v0.8.0...v0.8.1) (2026-09-13)


### Bug Fixes

* **release:** publish ecowitt adapter image ([#101](https://github.com/mholtzscher/hearth/issues/101)) ([3e7ba43](https://github.com/mholtzscher/hearth/commit/3e7ba4354fd3a560ab8fd3081ca0d1f79944463b))

## [0.8.0](https://github.com/mholtzscher/hearth/compare/v0.7.0...v0.8.0) (2026-09-13)


### Features

* **devices:** add durable entity event ingestion and history ([#89](https://github.com/mholtzscher/hearth/issues/89)) ([8aaba1d](https://github.com/mholtzscher/hearth/commit/8aaba1df808961473a19c01dc9c4e52bfefdab48))
* **ecowitt:** add MQTT weather adapter ([#100](https://github.com/mholtzscher/hearth/issues/100)) ([70f89fa](https://github.com/mholtzscher/hearth/commit/70f89faa7676ba726d72d34d05b17bce6abf19f8))
* **web:** show entity event history ([#92](https://github.com/mholtzscher/hearth/issues/92)) ([e4e5478](https://github.com/mholtzscher/hearth/commit/e4e547810c3100414dc8a79f13ceeca697080c80))
* **web:** support Tailscale remote access in dev server ([381cc53](https://github.com/mholtzscher/hearth/commit/381cc537553ffd9acc92cf85352f76c7f408a649))
* **zigbee2mqtt:** support occupancy and illuminance ([#93](https://github.com/mholtzscher/hearth/issues/93)) ([9bfee97](https://github.com/mholtzscher/hearth/commit/9bfee9770939174dcea35d822a88344b53add7bb))
* **zigbee2mqtt:** use Mosquitto broker ([#96](https://github.com/mholtzscher/hearth/issues/96)) ([b4d9342](https://github.com/mholtzscher/hearth/commit/b4d9342fbeedb152a1baa05d38f968f1340abe3c))


### Bug Fixes

* **devices:** resolve durable fact review findings ([37f381b](https://github.com/mholtzscher/hearth/commit/37f381bfb6632c7909d80c72fbaf2a695347e214))

## [0.7.0](https://github.com/mholtzscher/hearth/compare/v0.6.0...v0.7.0) (2026-09-10)


### Features

* **automations:** implement durable manual execution and management ([#70](https://github.com/mholtzscher/hearth/issues/70)) ([02c2f0e](https://github.com/mholtzscher/hearth/commit/02c2f0e3aa03f0258a73a2ae30b4c8705126294d))
* **automations:** match household cron minutes with first-fold semantics ([#72](https://github.com/mholtzscher/hearth/issues/72)) ([5803374](https://github.com/mholtzscher/hearth/commit/5803374daaeba26864a5374dc80bd1c4e1d5af69))
* **zigbee2mqtt:** add humidity and battery sensors ([#67](https://github.com/mholtzscher/hearth/issues/67)) ([f94ac04](https://github.com/mholtzscher/hearth/commit/f94ac043e7d50bd5cd69aa9deddb099a69550a3d))
* **zigbee2mqtt:** support smart plug entities ([#75](https://github.com/mholtzscher/hearth/issues/75)) ([9c76b7c](https://github.com/mholtzscher/hearth/commit/9c76b7cf15c1536e2ac3ea22c7cfd70143c20729))

## [0.6.0](https://github.com/mholtzscher/hearth/compare/v0.5.0...v0.6.0) (2026-09-08)


### Features

* **logging:** add startup and failure diagnostics ([#59](https://github.com/mholtzscher/hearth/issues/59)) ([01cd29c](https://github.com/mholtzscher/hearth/commit/01cd29c439f6575787c566fac23c29fc0b3a7acc))
* **zigbee2mqtt:** add bulb settings and actions ([#66](https://github.com/mholtzscher/hearth/issues/66)) ([e41d70f](https://github.com/mholtzscher/hearth/commit/e41d70f0e0ac11d6ad53d8c8b037fca91f6f3d78))
* **zigbee2mqtt:** add native bulb color support ([#60](https://github.com/mholtzscher/hearth/issues/60)) ([2fb6d12](https://github.com/mholtzscher/hearth/commit/2fb6d12aabd24c2acced37d3bddeddd883b8d45e))

## [0.5.0](https://github.com/mholtzscher/hearth/compare/v0.4.0...v0.5.0) (2026-09-05)


### Features

* **devices:** implement entity state history end-to-end ([#53](https://github.com/mholtzscher/hearth/issues/53)) ([7c0e74b](https://github.com/mholtzscher/hearth/commit/7c0e74b7e1cd02e9ef4d8667319fb5e658bb1954))

## [0.4.0](https://github.com/mholtzscher/hearth/compare/v0.3.0...v0.4.0) (2026-09-04)


### Features

* **web:** publish dashboard container image on release ([#54](https://github.com/mholtzscher/hearth/issues/54)) ([a92508c](https://github.com/mholtzscher/hearth/commit/a92508c9acfca05cb431f80cb692399dc737123d))

## [0.3.0](https://github.com/mholtzscher/hearth/compare/v0.2.0...v0.3.0) (2026-09-04)


### Features

* **adapter:** add owned mapping inventory ([#44](https://github.com/mholtzscher/hearth/issues/44)) ([ffd27d7](https://github.com/mholtzscher/hearth/commit/ffd27d713b7274deb7d5656682c1c2a5486838e6))
* **adapter:** add Zigbee2MQTT adapter ([#47](https://github.com/mholtzscher/hearth/issues/47)) ([6bc6371](https://github.com/mholtzscher/hearth/commit/6bc63719e19aed38a6b8b2afaff875d8b48fbc3c))
* **adapter:** plan Zigbee2MQTT entities ([#50](https://github.com/mholtzscher/hearth/issues/50)) ([b02d431](https://github.com/mholtzscher/hearth/commit/b02d431ce0e3b8ed1ede92ed3e0edc3070c72929))
* add adapter health and entity availability ([#30](https://github.com/mholtzscher/hearth/issues/30)) ([fd9d55b](https://github.com/mholtzscher/hearth/commit/fd9d55bf7d310d7c377346dc5cd0de5d256aeb9a))
* **devices:** add entity enablement ([#24](https://github.com/mholtzscher/hearth/issues/24)) ([f131515](https://github.com/mholtzscher/hearth/commit/f131515a7ef42d7bffffc7417a2cff7d408bc168))
* **web:** add hearth debug dashboard ([#49](https://github.com/mholtzscher/hearth/issues/49)) ([36b297b](https://github.com/mholtzscher/hearth/commit/36b297ba7aadc9df29ce8045eb4e045af6cfd0ad))

## [0.2.0](https://github.com/mholtzscher/hearth/compare/v0.1.0...v0.2.0) (2026-08-26)


### Features

* **hearthd:** allow non-loopback http binding ([#22](https://github.com/mholtzscher/hearth/issues/22)) ([4ebcec0](https://github.com/mholtzscher/hearth/commit/4ebcec05b1f199dbbc111ee76f2c55807ac90277))

## 0.1.0 (2026-08-26)


### Features

* add first-light foundation ([#2](https://github.com/mholtzscher/hearth/issues/2)) ([ca34522](https://github.com/mholtzscher/hearth/commit/ca345220e489a9c7d7e9ab062c40282b23861a97))
* **devices:** add audited command orchestration ([#8](https://github.com/mholtzscher/hearth/issues/8)) ([3ea6b46](https://github.com/mholtzscher/hearth/commit/3ea6b4642980af8138edf4b516e3fbc4f5fc3a89))
* **devices:** add resource discovery and command history ([#17](https://github.com/mholtzscher/hearth/issues/17)) ([cc26d09](https://github.com/mholtzscher/hearth/commit/cc26d09749fd7b4e00ba28093a41fbc06c76816d))
* **devices:** add SQLite registration and command ledger ([#5](https://github.com/mholtzscher/hearth/issues/5)) ([5b37414](https://github.com/mholtzscher/hearth/commit/5b374141061dcb334d19b659b6c6d6904d380f15))
* **devices:** support multi-entity registration ([#16](https://github.com/mholtzscher/hearth/issues/16)) ([4af8ede](https://github.com/mholtzscher/hearth/commit/4af8ede2b10af8865391fd73b9c2b4f81e0520ff))
* **hearthd:** add durable observation projection ([#7](https://github.com/mholtzscher/hearth/issues/7)) ([beb445c](https://github.com/mholtzscher/hearth/commit/beb445c3a7779636886e1d31816b79a656c45a41))
* **homeassistant:** add disposable migration adapter ([#9](https://github.com/mholtzscher/hearth/issues/9)) ([7cff2f0](https://github.com/mholtzscher/hearth/commit/7cff2f0700308e2bbb2b0dd50b26eca192b9e66f))
* **sdk:** add adapter nats contracts ([#3](https://github.com/mholtzscher/hearth/issues/3)) ([4d4d44b](https://github.com/mholtzscher/hearth/commit/4d4d44b5f56b8864873ac60bf00cdc8b3b853b2b))
