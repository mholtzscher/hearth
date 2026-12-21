import { cleanup, render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, describe, expect, it } from "vitest";

import { parseAutomationResponse } from "../../../api/automation-json";
import type { AutomationTrigger } from "../../../api/types";
import { AutomationTriggerList } from "./trigger-description";

const triggers = `[{"kind":"sequence","id":"meter","stages":[
  {"kind":"held_state","entity_id":"ent_a","for_seconds":5,
   "comparisons":[{"value_pointer":"/count","operator":"gt","operand":9007199254740993}]},
  {"kind":"held_state","entity_id":"ent_b","for_seconds":10,
   "comparisons":[{"value_pointer":"/rate","operator":"lt","operand":1e-999}]}
]}]`;

const definition = `{"triggers":${triggers},"steps":[{"kind":"delay","id":"wait","duration_ms":1000}]}`;

interface WithTriggers {
  triggers: AutomationTrigger[];
}

describe(AutomationTriggerList, () => {
  afterEach(cleanup);

  it.each([
    {
      view: "definition",
      values: parseAutomationResponse<{ definition: WithTriggers }>(
        `{"definition":${definition}}`
      ).definition.triggers,
    },
    {
      view: "Run snapshot",
      values: parseAutomationResponse<{ run: { snapshot: WithTriggers } }>(
        `{"run":{"snapshot":${definition}}}`
      ).run.snapshot.triggers,
    },
    {
      view: "Skip",
      values: parseAutomationResponse<{
        skip: { matched_triggers: AutomationTrigger[] };
      }>(`{"skip":{"matched_triggers":${triggers}}}`).skip.matched_triggers,
    },
  ])("preserves sequence operand tokens in the $view", ({ values }) => {
    render(
      <MemoryRouter>
        <AutomationTriggerList labels={new Map()} triggers={values} />
      </MemoryRouter>
    );
    expect(screen.getByText("/count gt 9007199254740993")).toBeTruthy();
    expect(screen.getByText("/rate lt 1e-999")).toBeTruthy();
  });
});
