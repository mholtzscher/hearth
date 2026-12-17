import { http, HttpResponse } from "msw";

import type { Automation, Device, Entity, EntityState } from "../src/api/types";
import { applyChanges } from "../src/features/automations/changes";
import { readAutomationDocument } from "../src/features/automations/document";
import type { AutomationDocument } from "../src/features/automations/document";
import {
  automation,
  automationHandlers,
  destinationId,
} from "./automation-fixtures";
import { deviceId, entityId, fixtureEntity } from "./fixtures";
import { coreFixture } from "./msw-handlers";

/**
 * Synthetic Automations for the graph stories: a short line, a branching
 * Automation and a long nightly routine. They do not execute.
 */
export const porchOffAutomationId = "aut_01920000-0000-7000-8000-000000000004";

const graphDevices = (entries: [number, string][]): Device[] =>
  entries.map(([number, name]) => ({
    id: deviceId(number),
    kind: "device",
    name,
    adapter_name: name,
    name_override: null,
  }));

const devices = graphDevices([
  [701, "Porch sensor"],
  [702, "Porch switch"],
  [704, "Bedside button"],
  [705, "Front door lock"],
  [706, "Garage door opener"],
  [707, "Living room switch"],
  [708, "Kitchen switch"],
  [709, "TV plug"],
  [710, "Hallway"],
  [711, "Hallway dimmer"],
  [712, "Bedroom window"],
  [713, "House"],
]);

const graphBase = fixtureEntity(1);
const graphEntity = (
  number: number,
  device: number,
  name: string,
  type: string,
  value: unknown,
  operations: Record<string, unknown> = {},
  {
    state: support = {},
    quantities,
  }: {
    state?: Record<string, unknown>;
    quantities?: Entity["quantities"];
  } = {}
): Entity => {
  const base = structuredClone(graphBase);
  return {
    ...base,
    id: entityId(number),
    device_id: deviceId(device),
    name,
    adapter_name: name,
    type: `hearth.${type}/v1`,
    support: { state: support, operations },
    quantities,
    state: base.state && {
      ...base.state,
      value,
      observation_id: `obs_story_${number}`,
    },
  };
};

/** The Entities the graph stories describe, as Core lists them. */
const graphEntities: Entity[] = [
  graphEntity(701, 701, "Motion", "binarysensor", false),
  graphEntity(702, 702, "Porch light", "power", false, { set: {} }),
  graphEntity(
    703,
    701,
    "Illuminance",
    "numericsensor",
    4,
    {},
    {
      state: { unit: "lx", quantity_kind: "illuminance" },
      quantities: { "": { unit: "lx", label: "lx", fraction_digits: 0 } },
    }
  ),
  graphEntity(704, 704, "Button", "enumevent", {}),
  graphEntity(705, 705, "Front door", "lock", "unlocked", { set: {} }),
  graphEntity(
    706,
    706,
    "Garage door",
    "cover",
    { position: 0, motion: "idle" },
    { set: {}, stop: {} },
    {
      quantities: {
        "/position": { unit: "%", label: "%", fraction_digits: 0 },
      },
    }
  ),
  graphEntity(707, 707, "Living room light", "power", true, { set: {} }),
  graphEntity(708, 708, "Kitchen light", "power", true, { set: {} }),
  graphEntity(709, 709, "TV", "power", true, { set: {} }),
  graphEntity(
    710,
    710,
    "Thermostat",
    "thermostat",
    { mode: "heat", target_temperature_low: 18, target_temperature_high: 24 },
    { set_range: {}, set_mode: {} },
    {
      quantities: Object.fromEntries(
        ["/target_temperature_low", "/target_temperature_high"].map((path) => [
          path,
          { unit: "Cel", label: "°C", fraction_digits: 1 },
        ])
      ),
    }
  ),
  graphEntity(
    711,
    711,
    "Hallway brightness",
    "brightness",
    60,
    { set: {} },
    { quantities: { "": { unit: "%", label: "%", fraction_digits: 0 } } }
  ),
  graphEntity(712, 711, "Hallway light", "power", true, { set: {} }),
  graphEntity(713, 713, "Away mode", "power", false),
  graphEntity(714, 713, "Guest mode", "power", false),
  graphEntity(715, 712, "Contact", "binarysensor", true),
];

export const porchWait = readAutomationDocument(
  '{"name":"Porch lights","enabled":false,"triggers":[],"steps":[{"kind":"delay","id":"pause","duration_ms":300000},{"kind":"delay","id":"extra","duration_ms":60000}]}'
);
export const porchSuggestion = applyChanges(porchWait, [
  {
    op: "set",
    target: "step:pause",
    pointer: "/duration_ms",
    value: 600_000,
  },
  {
    op: "insert",
    at: { after: "step:pause" },
    value: {
      id: "ready",
      kind: "set_variables",
      assignments: { porch_ready: true },
    },
  },
  { op: "remove", target: "step:extra" },
]).document;

/** A cron Trigger, one admission Condition and a straight line of Steps. */
export const hallwayDocument: AutomationDocument = readAutomationDocument(`{
  "name": "Hallway light at dusk",
  "enabled": true,
  "triggers": [
    {
      "id": "dusk",
      "kind": "cron",
      "expression": "30 17 * * *"
    }
  ],
  "conditions": {
    "id": "lamp-off",
    "kind": "entity_state",
    "entity_id": "${entityId(14)}",
    "value_pointer": "",
    "operator": "eq",
    "operand": false
  },
  "steps": [
    {
      "id": "lamp-on",
      "kind": "command",
      "entity_id": "${entityId(14)}",
      "operation": "set",
      "parameters": {
        "value": true
      }
    },
    {
      "id": "settle",
      "kind": "delay",
      "duration_ms": 600000
    },
    {
      "id": "dim",
      "kind": "command",
      "entity_id": "${entityId(13)}",
      "operation": "set",
      "parameters": {
        "value": 40
      }
    },
    {
      "id": "tell",
      "kind": "notification",
      "destination_id": "${destinationId}",
      "title": "Hallway light",
      "message": "The hallway light is on for the evening."
    }
  ]
}`);

/** An Observation Trigger and a top-level If with a nested If on its else side. */
export const porchDocument: AutomationDocument = readAutomationDocument(`{
  "name": "Porch light on motion",
  "enabled": true,
  "triggers": [
    {
      "id": "motion",
      "kind": "observation",
      "entity_id": "${entityId(701)}",
      "dispositions": [
        "applied"
      ],
      "comparisons": [
        {
          "value_pointer": "",
          "operator": "eq",
          "operand": true
        }
      ]
    }
  ],
  "steps": [
    {
      "id": "dark",
      "kind": "if",
      "conditions": {
        "id": "dim-outside",
        "kind": "entity_state",
        "entity_id": "${entityId(703)}",
        "value_pointer": "",
        "operator": "lt",
        "operand": 10
      },
      "then": [
        {
          "id": "porch-on",
          "kind": "command",
          "entity_id": "${entityId(702)}",
          "operation": "set",
          "parameters": {
            "value": true
          }
        },
        {
          "id": "hold",
          "kind": "delay",
          "duration_ms": 120000
        },
        {
          "id": "porch-off",
          "kind": "command",
          "entity_id": "${entityId(702)}",
          "operation": "set",
          "parameters": {
            "value": false
          }
        }
      ],
      "else": [
        {
          "id": "locked-up",
          "kind": "if",
          "conditions": {
            "id": "door-locked",
            "kind": "entity_state",
            "entity_id": "${entityId(705)}",
            "value_pointer": "",
            "operator": "eq",
            "operand": "locked"
          },
          "then": [
            {
              "id": "motion-alert",
              "kind": "notification",
              "destination_id": "${destinationId}",
              "title": "Porch",
              "message": "Motion at the porch while the house is locked."
            }
          ]
        }
      ]
    }
  ]
}`);

/**
 * Two Triggers, an admission Condition and nine checks nested three deep,
 * with every node kind and a Choose with a default.
 */
export const goodnightDocument: AutomationDocument = readAutomationDocument(`{
  "name": "Goodnight routine",
  "enabled": true,
  "triggers": [
    {
      "id": "nightly",
      "kind": "cron",
      "expression": "30 22 * * *"
    },
    {
      "id": "bedside",
      "kind": "entity_event",
      "entity_id": "${entityId(704)}",
      "event_name": "single_press"
    }
  ],
  "conditions": {
    "id": "someone-home",
    "kind": "entity_state",
    "entity_id": "${entityId(713)}",
    "value_pointer": "",
    "operator": "eq",
    "operand": false
  },
  "steps": [
    {
      "id": "mark",
      "kind": "set_variables",
      "assignments": {
        "routine": "goodnight"
      }
    },
    {
      "id": "lock",
      "kind": "command",
      "entity_id": "${entityId(705)}",
      "operation": "set",
      "parameters": {
        "value": "locked"
      }
    },
    {
      "id": "lock-check",
      "kind": "if",
      "conditions": {
        "id": "not-locked",
        "kind": "entity_state",
        "entity_id": "${entityId(705)}",
        "value_pointer": "",
        "operator": "ne",
        "operand": "locked",
        "max_age_seconds": 30
      },
      "then": [
        {
          "id": "lock-failed",
          "kind": "notification",
          "destination_id": "${destinationId}",
          "title": "Front door",
          "message": "The front door did not lock."
        }
      ]
    },
    {
      "id": "garage-position",
      "kind": "read_state",
      "entity_id": "${entityId(706)}",
      "value_pointer": "/position",
      "on_unusable": "null"
    },
    {
      "id": "garage-open",
      "kind": "if",
      "conditions": {
        "id": "garage-up",
        "kind": "entity_state",
        "entity_id": "${entityId(706)}",
        "value_pointer": "/position",
        "operator": "gt",
        "operand": 0
      },
      "then": [
        {
          "id": "close-garage",
          "kind": "command",
          "entity_id": "${entityId(706)}",
          "operation": "set",
          "parameters": {
            "position": 0
          }
        },
        {
          "id": "garage-wait",
          "kind": "delay",
          "duration_ms": 30000
        },
        {
          "id": "garage-still-open",
          "kind": "if",
          "conditions": {
            "id": "garage-still-up",
            "kind": "entity_state",
            "entity_id": "${entityId(706)}",
            "value_pointer": "/position",
            "operator": "gt",
            "operand": 0
          },
          "then": [
            {
              "id": "garage-alert",
              "kind": "notification",
              "destination_id": "${destinationId}",
              "title": "Garage door",
              "message": "The garage door is still open."
            }
          ]
        }
      ]
    },
    {
      "id": "living-off",
      "kind": "command",
      "entity_id": "${entityId(707)}",
      "operation": "set",
      "parameters": {
        "value": false
      }
    },
    {
      "id": "kitchen-off",
      "kind": "command",
      "entity_id": "${entityId(708)}",
      "operation": "set",
      "parameters": {
        "value": false
      }
    },
    {
      "id": "tv-off",
      "kind": "command",
      "entity_id": "${entityId(709)}",
      "operation": "set",
      "parameters": {
        "value": false
      }
    },
    {
      "id": "heating",
      "kind": "choose",
      "branches": [
        {
          "id": "freezing",
          "conditions": {
            "id": "below-zero",
            "kind": "entity_state",
            "entity_id": "${entityId(101)}",
            "value_pointer": "",
            "operator": "lt",
            "operand": 0
          },
          "steps": [
            {
              "id": "heat-high",
              "kind": "command",
              "entity_id": "${entityId(710)}",
              "operation": "set_range",
              "parameters": {
                "low": 19000,
                "high": 24000
              }
            }
          ]
        },
        {
          "id": "cold",
          "conditions": {
            "id": "below-eight",
            "kind": "entity_state",
            "entity_id": "${entityId(101)}",
            "value_pointer": "",
            "operator": "lt",
            "operand": 8000
          },
          "steps": [
            {
              "id": "heat-mid",
              "kind": "command",
              "entity_id": "${entityId(710)}",
              "operation": "set_range",
              "parameters": {
                "low": 18000,
                "high": 24000
              }
            }
          ]
        }
      ],
      "default": [
        {
          "id": "heat-low",
          "kind": "command",
          "entity_id": "${entityId(710)}",
          "operation": "set_range",
          "parameters": {
            "low": 17000,
            "high": 24000
          }
        }
      ]
    },
    {
      "id": "guest-mode",
      "kind": "if",
      "conditions": {
        "id": "guests",
        "kind": "entity_state",
        "entity_id": "${entityId(714)}",
        "value_pointer": "",
        "operator": "eq",
        "operand": true
      },
      "then": [
        {
          "id": "hallway-dim",
          "kind": "command",
          "entity_id": "${entityId(711)}",
          "operation": "set",
          "parameters": {
            "value": 10
          }
        }
      ],
      "else": [
        {
          "id": "hallway-off",
          "kind": "command",
          "entity_id": "${entityId(712)}",
          "operation": "set",
          "parameters": {
            "value": false
          }
        },
        {
          "id": "porch-on",
          "kind": "if",
          "conditions": {
            "id": "porch-lit",
            "kind": "entity_state",
            "entity_id": "${entityId(702)}",
            "value_pointer": "",
            "operator": "eq",
            "operand": true
          },
          "then": [
            {
              "id": "porch-routine",
              "kind": "sub_automation",
              "automation_id": "${porchOffAutomationId}"
            }
          ]
        }
      ]
    },
    {
      "id": "settle",
      "kind": "delay",
      "duration_ms": 600000
    },
    {
      "id": "windows-open",
      "kind": "if",
      "conditions": {
        "id": "window-open",
        "kind": "entity_state",
        "entity_id": "${entityId(715)}",
        "value_pointer": "",
        "operator": "eq",
        "operand": true
      },
      "then": [
        {
          "id": "close-blinds",
          "kind": "function",
          "adapter_id": "blinds",
          "function_key": "close-group",
          "contract_fingerprint": "sha256-v1:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
          "arguments": {
            "group": "bedroom"
          }
        },
        {
          "id": "rain-expected",
          "kind": "if",
          "conditions": {
            "id": "raining",
            "kind": "entity_state",
            "entity_id": "${entityId(105)}",
            "value_pointer": "",
            "operator": "gt",
            "operand": 0
          },
          "then": [
            {
              "id": "heavy-rain",
              "kind": "if",
              "conditions": {
                "id": "pouring",
                "kind": "entity_state",
                "entity_id": "${entityId(105)}",
                "value_pointer": "",
                "operator": "gt",
                "operand": 5
              },
              "then": [
                {
                  "id": "windows-urgent",
                  "kind": "notification",
                  "destination_id": "${destinationId}",
                  "title": "Windows",
                  "message": "Heavy rain and the bedroom window is open."
                }
              ],
              "else": [
                {
                  "id": "windows-rain",
                  "kind": "notification",
                  "destination_id": "${destinationId}",
                  "title": "Windows",
                  "message": "The bedroom window is open and rain is expected."
                }
              ]
            }
          ]
        }
      ]
    },
    {
      "id": "goodnight",
      "kind": "notification",
      "destination_id": "${destinationId}",
      "title": "Goodnight",
      "message": "The house is settled."
    }
  ]
}`);

const porchOff: Automation = {
  ...automation,
  id: porchOffAutomationId,
  revision: 1,
  definition: {
    name: "Porch light off",
    enabled: false,
    triggers: [],
    steps: [
      {
        id: "off",
        kind: "command",
        entity_id: entityId(702),
        operation: "set",
        parameters: { value: false },
      },
    ],
  },
};

export const graphHousehold = coreFixture({
  entities: graphEntities,
  extraDevices: devices,
});

/** Trigger stories use the Porch light for holds and Core's °C → mCel pairing. */
export const triggerHousehold = coreFixture({
  entities: [
    ...graphEntities,
    fixtureEntity(114, { device_id: deviceId(714) }),
    {
      ...graphEntity(716, 715, "Hall button", "enumevent", null),
      state: null,
      support: { events: { names: ["single_press", "double_press"] } },
    },
  ],
  extraDevices: [
    ...devices,
    ...graphDevices([
      [714, "Bedroom sensor"],
      [715, "Hall button"],
    ]),
  ],
});

export const graphWithHallwayLamp = (state: EntityState) =>
  coreFixture({
    entities: (entity) => [...graphEntities, { ...entity(14), state }],
    extraDevices: devices,
  });

/** Destination and child Automation reads made by the graph. */
export const automationGraphHandlers = () => [
  ...automationHandlers(),
  http.get(`/v1/automations/${porchOffAutomationId}`, () =>
    HttpResponse.json(porchOff)
  ),
];
