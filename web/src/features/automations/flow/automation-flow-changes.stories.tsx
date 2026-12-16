import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, fn } from "storybook/test";

import type { AutomationChanges } from "../../../api/agent";
import { applyChanges } from "../changes";
import { readAutomationDocument } from "../document";
import { AutomationFlow } from "./automation-flow";
import { flowMeta, node, placed } from "./flow-story-helpers";

const base = readAutomationDocument(
  '{"name":"Porch lights","enabled":false,"triggers":[],"steps":[{"kind":"delay","id":"pause","duration_ms":300000},{"kind":"delay","id":"extra","duration_ms":60000}]}'
);
const proposal: AutomationChanges = {
  kind: "hearth.automation_changes",
  schema_version: 1,
  artifact_id: "aart_019a5b00-0000-7000-8000-000000000002",
  base: { mode: "create", definition_sha256: "0".repeat(64) },
  summary: "Wait ten minutes, then remember that the porch is ready.",
  changes: [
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
  ],
  definition_json:
    '{"name":"Porch lights","enabled":false,"triggers":[],"steps":[{"kind":"delay","id":"pause","duration_ms":600000},{"kind":"set_variables","id":"ready","assignments":{"porch_ready":true}}]}',
};

const meta = {
  title: "Components/Automations/Flow/Draft changes",
  component: AutomationFlow,
  tags: ["ai-generated"],
  decorators: flowMeta.decorators,
  beforeEach: flowMeta.beforeEach,
  parameters: flowMeta.parameters,
  args: {
    document: applyChanges(base, proposal.changes).document,
    saved: base,
    suggestionPast: [base],
    variant: "panel",
    mode: "edit",
    onChange: fn(),
    onFocusTarget: fn(),
    headingLevel: 2,
    showHeading: true,
  },
} satisfies Meta<typeof AutomationFlow>;
export default meta;
type Story = StoryObj<typeof meta>;

export const AfterSuggestion: Story = {
  play: async ({ canvasElement }) => {
    await placed(canvasElement);
    await expect(node(canvasElement, "ready")).toHaveTextContent("Added");
    await expect(node(canvasElement, "pause")).toHaveTextContent("Changed");
  },
};
