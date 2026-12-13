import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, fn, userEvent, waitFor } from "storybook/test";

import { hallwayDocument } from "../../../../.storybook/automation-graph-fixtures";
import { entityId } from "../../../../.storybook/fixtures";
import { readAutomationDocument } from "../document";
import { AutomationFlow } from "./automation-flow";
import { flowMeta, node, placed } from "./flow-story-helpers";

const porchLights = readAutomationDocument(`{
  "name": "Light the porch",
  "enabled": true,
  "triggers": [
    {
      "id": "dark",
      "kind": "observation",
      "entity_id": "${entityId(703)}",
      "dispositions": ["applied"],
      "previous_comparisons": [{"value_pointer": "", "operator": "gte", "operand": 10}],
      "comparisons": [{"value_pointer": "", "operator": "lt", "operand": 10}]
    },
    {
      "id": "home",
      "kind": "observation",
      "entity_id": "${entityId(713)}",
      "dispositions": ["applied"],
      "previous_comparisons": [{"value_pointer": "", "operator": "eq", "operand": true}],
      "comparisons": [{"value_pointer": "", "operator": "eq", "operand": false}]
    },
    {"id": "evening", "kind": "cron", "expression": "30 17 * * *"}
  ],
  "steps": [
    {
      "id": "porch-on",
      "kind": "command",
      "entity_id": "${entityId(702)}",
      "operation": "set",
      "parameters": {"value": true}
    }
  ]
}`);

const meta = {
  title: "Components/Automations/Flow/Triggers",
  component: AutomationFlow,
  tags: ["ai-generated"],
  decorators: flowMeta.decorators,
  beforeEach: flowMeta.beforeEach,
  parameters: flowMeta.parameters,
  args: {
    document: porchLights,
    variant: "panel",
    headingLevel: 2,
    showHeading: true,
  },
} satisfies Meta<typeof AutomationFlow>;
export default meta;
type Story = StoryObj<typeof meta>;

/** Each alternative starts the same porch light action. */
export const MixedStarts: Story = {
  play: async ({ canvas, canvasElement }) => {
    await placed(canvasElement);
    await waitFor(() => {
      expect(canvas.getAllByRole("article", { name: /^When:/u })).toHaveLength(
        3
      );
      expect(node(canvasElement, "#start/trigger/dark")).toHaveAccessibleName(
        /When: Illuminance, drops below 10\s+lx/u
      );
      expect(node(canvasElement, "#start/trigger/home")).toHaveAccessibleName(
        "When: Away mode, turns off"
      );
      expect(
        node(canvasElement, "#start/trigger/evening")
      ).toHaveAccessibleName(/When: Every day at 5:30\s+PM/u);
    });
  },
};

/** Removing the middle start leaves its neighbours intact. Undo restores it. */
export const RemoveSecondTrigger: Story = {
  args: { mode: "edit", onChange: fn() },
  play: async ({ args, canvas, canvasElement }) => {
    await placed(canvasElement);
    const [dark, , evening] = porchLights.definition.triggers;
    const home = "When: Away mode, turns off";
    await canvas.findByRole("article", { name: home });
    await userEvent.click(node(canvasElement, "#start/trigger/home"));
    await expect(
      await canvas.findByRole("button", { name: /observation · home/u })
    ).toHaveAttribute("aria-expanded", "true");
    await userEvent.click(
      canvas.getByRole("button", { name: "Remove Trigger" })
    );
    await waitFor(() => {
      expect(args.onChange).toHaveBeenLastCalledWith(
        expect.objectContaining({
          definition: { ...porchLights.definition, triggers: [dark, evening] },
        })
      );
      expect(canvas.queryByRole("article", { name: home })).toBeNull();
      expect(node(canvasElement, "#start/trigger/dark")).toHaveAccessibleName(
        /When: Illuminance, drops below 10\s+lx/u
      );
    });
    await userEvent.click(canvas.getByRole("button", { name: "Undo" }));
    await waitFor(() =>
      expect(args.onChange).toHaveBeenLastCalledWith(porchLights)
    );
    await expect(
      await canvas.findByRole("article", { name: home })
    ).toBeVisible();
    await expect(
      canvas.queryByRole("button", { name: "Remove Trigger" })
    ).toBeNull();
  },
};

/** Adding a morning schedule opens it for editing and keeps the dusk start. */
export const AddTrigger: Story = {
  args: { document: hallwayDocument, mode: "edit", onChange: fn() },
  play: async ({ args, canvas, canvasElement }) => {
    await placed(canvasElement);
    const dusk = /When: Every day at 5:30\s+PM/u;
    await userEvent.click(await canvas.findByRole("article", { name: dusk }));
    await userEvent.click(
      await canvas.findByRole("button", { name: "Add Trigger" })
    );
    await expect(
      await canvas.findByRole("article", {
        name: /When: Every day at 7:00\s+AM/u,
      })
    ).toBeVisible();
    await expect(canvas.getByRole("article", { name: dusk })).toBeVisible();
    await waitFor(() =>
      expect(canvas.getByLabelText("Cron · household timezone")).toHaveValue(
        "0 7 * * *"
      )
    );
    await expect(args.onChange).toHaveBeenLastCalledWith(
      expect.objectContaining({
        definition: {
          ...hallwayDocument.definition,
          triggers: [
            ...hallwayDocument.definition.triggers,
            expect.objectContaining({ kind: "cron", expression: "0 7 * * *" }),
          ],
        },
      })
    );
  },
};
