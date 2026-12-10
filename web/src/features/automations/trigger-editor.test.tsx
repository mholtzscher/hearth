import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";

import type {
  AutomationDefinition,
  AutomationTrigger,
  Entity,
} from "../../api/types";
import type { Context } from "./condition-editor";
import { TriggerEditor } from "./trigger-editor";

const entity = {
  id: "ent_air",
  name: "Office air sensor",
  type: "hearth.binarysensor/v1",
  support: { operations: {} },
} as unknown as Entity;

const triggers: AutomationTrigger[] = [
  {
    id: "air-offline",
    kind: "held_availability",
    entity_id: "ent_air",
    statuses: ["unavailable", "unknown"],
    for_seconds: 3600,
  },
  {
    id: "co2-unusual",
    kind: "held_baseline",
    entity_id: "ent_air",
    value_pointer: "",
    direction: "above",
    deviations: 3.5,
    for_seconds: 1800,
  },
];

const definition: AutomationDefinition = {
  name: "Air check",
  enabled: true,
  triggers,
  steps: [{ id: "wait", kind: "delay", duration_ms: 1000 }],
};

const noop = () => {};
const ctx: Context = {
  document: { source: JSON.stringify(definition), definition },
  resources: { entities: [entity] },
  apply: noop,
  sequence: noop,
  invalid: {},
  setInvalid: noop,
};

describe("Trigger editor", () => {
  afterEach(cleanup);

  it("shows Trigger kinds this form does not edit read-only", () => {
    render(<TriggerEditor ctx={ctx} />);
    expect(
      screen.getAllByText(
        "This Trigger kind is read-only here. Edit it in the whole Automation JSON."
      )
    ).toHaveLength(2);
    expect(screen.queryByLabelText("Entity")).toBeNull();
    expect(screen.getByText("held availability · air-offline")).not.toBeNull();
    expect(screen.getByText("held baseline · co2-unusual")).not.toBeNull();
    expect(
      screen.getAllByRole("button", { name: "Remove Trigger" })
    ).toHaveLength(2);
  });
});
