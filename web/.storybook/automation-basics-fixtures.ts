import type {
  AutomationCondition,
  AutomationDefinition,
  AutomationHistoryEntry,
  AutomationStep,
  AutomationTrigger,
} from "../src/api/types";
import { readAutomationDocument } from "../src/features/automations/document";
import type { AutomationDocument } from "../src/features/automations/document";
import { destinationId } from "./automation-fixtures";
import { porchOffAutomationId } from "./automation-graph-fixtures";
import { id, runEntry, Trace } from "./automation-run-fixtures";
import { entityId } from "./fixtures";

/**
 * The smallest real Automations that each show one control-flow construct, for
 * the graph's Basics stories. They reuse the graph stories' Entities (701 to
 * 715), are validated by `readAutomationDocument` like every fixture, and do
 * not execute. Run fixtures fall on the fixture household's wall clock
 * (America/New_York) before the preview's fixed clock.
 */

// Entities from the graph fixtures, by what they are.
const motion = 701;
const porchLight = 702;
const illuminance = 703;
const button = 704;
const frontDoor = 705;
const livingLight = 707;
const kitchenLight = 708;
const tv = 709;
const awayMode = 713;
const guestMode = 714;
const contact = 715;

// Building blocks, so each Automation reads as its construct.

const turn = (
  stepId: string,
  entity: number,
  value: boolean
): AutomationStep => ({
  id: stepId,
  kind: "command",
  entity_id: entityId(entity),
  operation: "set",
  parameters: { value },
});
const wait = (stepId: string, seconds: number): AutomationStep => ({
  id: stepId,
  kind: "delay",
  duration_ms: seconds * 1000,
});
const isOn = (
  conditionId: string,
  entity: number,
  operand: unknown = true,
  operator: "eq" | "ne" | "lt" | "gt" = "eq"
) => ({
  id: conditionId,
  kind: "entity_state" as const,
  entity_id: entityId(entity),
  value_pointer: "",
  operator,
  operand,
});
const evening: AutomationTrigger = {
  id: "evening",
  kind: "cron",
  expression: "0 18 * * *",
};
const motionStarts: AutomationTrigger = {
  id: "motion",
  kind: "observation",
  entity_id: entityId(motion),
  dispositions: ["applied"],
  comparisons: [{ value_pointer: "", operator: "eq", operand: true }],
};
const press: AutomationTrigger = {
  id: "press",
  kind: "entity_event",
  entity_id: entityId(button),
  event_name: "single_press",
};

/** A definition through the same reader every fixture uses, so it is valid by construction. */
const automation = (
  name: string,
  fields: Partial<AutomationDefinition> & { steps: AutomationStep[] }
): AutomationDocument =>
  readAutomationDocument(
    JSON.stringify({ name, enabled: true, triggers: [evening], ...fields })
  );

const lightOn = turn("light-on", porchLight, true);
const lightOff = turn("light-off", porchLight, false);

// How it starts

export const scheduleTrigger = automation("Schedule Trigger", {
  steps: [lightOn],
});
export const stateChangeTrigger = automation("State change Trigger", {
  triggers: [motionStarts],
  steps: [lightOn],
});
export const stateTransitionTrigger = automation("State change from a value", {
  triggers: [
    {
      id: "door-opens",
      kind: "observation",
      entity_id: entityId(contact),
      dispositions: ["applied"],
      comparisons: [{ value_pointer: "", operator: "eq", operand: true }],
      previous_comparisons: [
        { value_pointer: "", operator: "eq", operand: false },
      ],
    },
  ],
  steps: [lightOn],
});
export const entityEventTrigger = automation("Device event Trigger", {
  triggers: [press],
  steps: [lightOn],
});
export const heldStateTrigger = automation("Held State Trigger", {
  triggers: [
    {
      id: "left-open",
      kind: "held_state",
      entity_id: entityId(contact),
      comparisons: [{ value_pointer: "", operator: "eq", operand: true }],
      for_seconds: 300,
    },
  ],
  steps: [lightOn],
});
export const severalTriggers = automation("Several Triggers", {
  triggers: [evening, motionStarts, press],
  steps: [lightOn],
});
export const noTriggers = automation("No Triggers", {
  triggers: [],
  steps: [lightOn],
});

// Whether it runs at all

export const onlyIf = automation("Only if", {
  conditions: isOn("away-off", awayMode, false),
  steps: [lightOn],
});
const onlyIfGroupCondition: AutomationCondition = {
  id: "ready",
  kind: "all",
  children: [
    isOn("away-off", awayMode, false),
    {
      id: "dark-or-guests",
      kind: "any",
      children: [
        isOn("dark", illuminance, 10, "lt"),
        isOn("guests", guestMode),
      ],
    },
    { id: "not-open", kind: "not", child: isOn("open", contact) },
  ],
};
export const onlyIfGroup = automation("Only if with a group", {
  conditions: onlyIfGroupCondition,
  steps: [lightOn],
});

// Straight line

export const stepsInSequence = automation("Steps in sequence", {
  steps: [
    turn("living-off", livingLight, false),
    turn("kitchen-off", kitchenLight, false),
    turn("tv-off", tv, false),
  ],
});
export const waitBetweenSteps = automation("Wait between Steps", {
  steps: [lightOn, wait("hold", 120), lightOff],
});

// Branching

/** If's Yes side; a literal `then` key reads as a thenable to the linter. */
const thenKey = ["t", "h", "e", "n"].join("");
const ifStep = (
  stepId: string,
  conditions: unknown,
  then: AutomationStep[],
  otherwise?: AutomationStep[]
): AutomationStep =>
  ({
    id: stepId,
    kind: "if",
    conditions,
    [thenKey]: then,
    ...(otherwise ? { else: otherwise } : {}),
  }) as unknown as AutomationStep;
const branch = (
  branchId: string,
  conditions: unknown,
  steps: AutomationStep[]
) => ({
  id: branchId,
  conditions,
  steps,
});
const chooseStep = (
  stepId: string,
  branches: ReturnType<typeof branch>[],
  fallback?: AutomationStep[]
): AutomationStep =>
  ({
    id: stepId,
    kind: "choose",
    branches,
    ...(fallback ? { default: fallback } : {}),
  }) as AutomationStep;

const darkCheck = (
  stepId = "dark",
  then = [lightOn],
  otherwise?: AutomationStep[]
) => ifStep(stepId, isOn("is-dark", illuminance, 10, "lt"), then, otherwise);
const after = turn("tv-off", tv, false);

export const ifWithoutElse = automation("If without Else", {
  steps: [darkCheck(), after],
});
export const ifWithElse = automation("If with Else", {
  steps: [darkCheck("dark", [lightOn], [lightOff]), after],
});
export const ifOnGroup = automation("If on a group", {
  steps: [
    ifStep(
      "ready",
      {
        id: "ready-all",
        kind: "all",
        children: [
          isOn("is-dark", illuminance, 10, "lt"),
          {
            id: "home",
            kind: "any",
            children: [
              isOn("away-off", awayMode, false),
              isOn("guests", guestMode),
            ],
          },
          { id: "not-open", kind: "not", child: isOn("open", contact) },
        ],
      },
      [lightOn]
    ),
    after,
  ],
});
export const ifOnTrigger = automation("If on which Trigger started it", {
  triggers: [motionStarts, press],
  steps: [
    ifStep(
      "by-button",
      { id: "pressed", kind: "trigger", trigger_ids: ["press"] },
      [lightOn],
      [turn("living-on", livingLight, true)]
    ),
  ],
});
export const ifOnExpression = automation("If on an expression", {
  variables: { late: true },
  steps: [
    ifStep("is-late", { id: "late", kind: "expression", expr: "vars.late" }, [
      lightOff,
    ]),
    after,
  ],
});

const brightnessBranches = {
  freezing: branch("very-dark", isOn("below-two", illuminance, 2, "lt"), [
    turn("living-on", livingLight, true),
  ]),
  dim: branch("dim", isOn("below-ten", illuminance, 10, "lt"), [lightOn]),
  dusk: branch("dusk", isOn("below-fifty", illuminance, 50, "lt"), [
    turn("kitchen-on", kitchenLight, true),
  ]),
};
export const chooseWithOneBranch = automation("Choose with one branch", {
  steps: [chooseStep("light", [brightnessBranches.dim]), after],
});
export const chooseWithDefault = automation("Choose with Default", {
  steps: [
    chooseStep(
      "light",
      [brightnessBranches.freezing, brightnessBranches.dim],
      [lightOff]
    ),
    after,
  ],
});
export const chooseWithoutDefault = automation("Choose without Default", {
  steps: [
    chooseStep("light", [brightnessBranches.freezing, brightnessBranches.dim]),
    after,
  ],
});
export const chooseWithThreeBranches = automation(
  "Choose with three branches",
  {
    steps: [
      chooseStep(
        "light",
        [
          brightnessBranches.freezing,
          brightnessBranches.dim,
          brightnessBranches.dusk,
        ],
        [lightOff]
      ),
      after,
    ],
  }
);

const doorCheck = (then: AutomationStep[], otherwise?: AutomationStep[]) =>
  ifStep("door", isOn("unlocked", frontDoor, "locked", "ne"), then, otherwise);
const lockDoor: AutomationStep = {
  id: "lock",
  kind: "command",
  entity_id: entityId(frontDoor),
  operation: "set",
  parameters: { value: "locked" },
};

export const ifInsideIf = automation("If inside If", {
  steps: [doorCheck([lockDoor, darkCheck()]), after],
});
export const chooseInsideIf = automation("Choose inside If", {
  steps: [
    doorCheck([
      lockDoor,
      chooseStep(
        "light",
        [brightnessBranches.freezing, brightnessBranches.dim],
        [lightOff]
      ),
    ]),
    after,
  ],
});
export const ifInsideChoose = automation("If inside a Choose branch", {
  steps: [
    chooseStep(
      "light",
      [
        branch("dim", isOn("below-ten", illuminance, 10, "lt"), [
          lightOn,
          ifStep("guests-home", isOn("guests", guestMode), [
            turn("living-on", livingLight, true),
          ]),
        ]),
      ],
      [lightOff]
    ),
    after,
  ],
});

/**
 * Seven checks inside each other: their innermost Step is at depth 8, the
 * deepest Core accepts (`automationStepMaxDepth` in branching.go).
 */
const nested = (level: number): AutomationStep[] =>
  level > 7
    ? [lightOn]
    : [
        ifStep(
          `level-${level}`,
          isOn(`c${level}`, level % 2 ? guestMode : awayMode, level % 2 === 1),
          nested(level + 1)
        ),
      ];
export const deepestNesting = automation("Deepest nesting", {
  steps: [...nested(1), after],
});

export const checkAsLastStep = automation("Check as the last Step", {
  steps: [turn("living-off", livingLight, false), darkCheck()],
});
export const checkThenMoreSteps = automation("Check followed by more Steps", {
  steps: [
    turn("living-off", livingLight, false),
    darkCheck(),
    turn("kitchen-off", kitchenLight, false),
    after,
  ],
});
export const checkFirst = automation("Check as the first Step", {
  steps: [darkCheck(), after],
});
export const checkUnderOnlyIf = automation("Check right under Only if", {
  conditions: isOn("away-off", awayMode, false),
  steps: [darkCheck(), after],
});

// Leaving the Automation

export const runAnother = automation("Run another Automation", {
  steps: [
    lightOn,
    {
      id: "porch-routine",
      kind: "sub_automation",
      automation_id: porchOffAutomationId,
    },
    after,
  ],
});

// Steps on the line

export const everyStepKind = automation("Every kind of Step", {
  variables: { routine: "evening" },
  steps: [
    lightOn,
    wait("hold", 60),
    {
      id: "tell",
      kind: "notification",
      destination_id: destinationId,
      title: "Porch",
      message: "The porch light is on.",
    },
    {
      id: "close-blinds",
      kind: "function",
      adapter_id: "blinds",
      function_key: "close-group",
      contract_fingerprint:
        "sha256-v1:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
      arguments: { group: "bedroom" },
    },
    { id: "mark", kind: "set_variables", assignments: { done: true } },
    {
      id: "read-door",
      kind: "read_state",
      entity_id: entityId(frontDoor),
      value_pointer: "",
      on_unusable: "null",
    },
  ] as AutomationStep[],
});

/** Branching basics in one Automation, for the phone story. */
export const branchingBasics = automation("Branching basics", {
  steps: [
    darkCheck("dark", [lightOn], [lightOff]),
    ifStep("guests-home", isOn("guests", guestMode), [
      turn("living-on", livingLight, true),
    ]),
    chooseStep(
      "screen",
      [
        branch("late", isOn("away", awayMode), [
          turn("tv-off-early", tv, false),
        ]),
      ],
      [turn("kitchen-off", kitchenLight, false)]
    ),
  ],
});

// Runs: every way through each branching construct.

const automationId = id("aut", 40);
let runNumber = 400;
const ranOn = (
  document: AutomationDocument,
  build: (trace: Trace) => Trace,
  start = "2026-11-08T23:00:00Z",
  failure?: string
): AutomationHistoryEntry => {
  runNumber += 1;
  const trace = build(new Trace(start));
  return runEntry(
    { id: automationId, snapshot: document.definition },
    {
      id: id("arn", runNumber),
      cause: { kind: "schedule" },
      matched_trigger_ids: ["evening"],
      started_at: start,
      condition_decision: { mode: "not_configured", bypass_requested: false },
      executions: trace.executions,
      completed_at: trace.now,
      ...(failure
        ? { status: "failed", failure_code: failure }
        : { status: "succeeded" }),
    }
  );
};
const dark = (value: number) => [{ id: "is-dark", entity: illuminance, value }];
const light = (trace: Trace, stepId: string, value: boolean) =>
  trace.command(stepId, { value });

export const ifWithoutElseYes = ranOn(ifWithoutElse, (trace) =>
  light(trace.ifStep("dark", "then", dark(4)), "light-on", true).command(
    "tv-off",
    { value: false }
  )
);
export const ifWithoutElseNo = ranOn(ifWithoutElse, (trace) =>
  trace.ifStep("dark", "else", dark(40)).command("tv-off", { value: false })
);
export const ifWithElseYes = ranOn(ifWithElse, (trace) =>
  light(trace.ifStep("dark", "then", dark(4)), "light-on", true).command(
    "tv-off",
    { value: false }
  )
);
export const ifWithElseNo = ranOn(ifWithElse, (trace) =>
  light(trace.ifStep("dark", "else", dark(40)), "light-off", false).command(
    "tv-off",
    { value: false }
  )
);

const reading = (value: number) => ({
  freezing: {
    branch: "very-dark",
    leaf: { id: "below-two", entity: illuminance, value },
  },
  dim: { branch: "dim", leaf: { id: "below-ten", entity: illuminance, value } },
  dusk: {
    branch: "dusk",
    leaf: { id: "below-fifty", entity: illuminance, value },
  },
});

export const chooseFirstBranch = ranOn(chooseWithThreeBranches, (trace) =>
  trace
    .choose("light", "very-dark", [reading(1).freezing])
    .command("living-on", { value: true })
    .command("tv-off", { value: false })
);
export const chooseLaterBranch = ranOn(chooseWithThreeBranches, (trace) =>
  trace
    .choose("light", "dusk", [
      reading(30).freezing,
      reading(30).dim,
      reading(30).dusk,
    ])
    .command("kitchen-on", { value: true })
    .command("tv-off", { value: false })
);
export const chooseDefault = ranOn(chooseWithThreeBranches, (trace) =>
  trace
    .choose("light", "default", [
      reading(80).freezing,
      reading(80).dim,
      reading(80).dusk,
    ])
    .command("light-off", { value: false })
    .command("tv-off", { value: false })
);
export const chooseNothingMatched = ranOn(chooseWithoutDefault, (trace) =>
  trace
    .choose("light", "none", [reading(80).freezing, reading(80).dim])
    .command("tv-off", { value: false })
);

const unlocked = (value: string) => [
  { id: "unlocked", entity: frontDoor, value },
];
export const ifInsideIfInnerNo = ranOn(ifInsideIf, (trace) =>
  trace
    .ifStep("door", "then", unlocked("unlocked"))
    .command("lock", { value: "locked" })
    .ifStep("dark", "else", dark(40))
    .command("tv-off", { value: false })
);
export const ifInsideIfOuterNo = ranOn(ifInsideIf, (trace) =>
  trace
    .ifStep("door", "else", unlocked("locked"))
    .command("tv-off", { value: false })
);
/** Outer Yes, and locking failed inside it: the Run stopped inside the outer check's Steps. */
export const ifInsideIfStoppedInside = ranOn(
  ifInsideIf,
  (trace) =>
    trace
      .ifStep("door", "then", unlocked("unlocked"))
      .command("lock", { value: "locked" }, { failed: "entity_unavailable" }),
  undefined,
  "entity_unavailable"
);
