import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, within } from "storybook/test";

import {
  goodnightDocument,
  hallwayDocument,
} from "../../../../.storybook/automation-graph-fixtures";
import {
  goodnightGarage,
  hallwaySkipped,
} from "../../../../.storybook/automation-run-fixtures";
import { entityId } from "../../../../.storybook/fixtures";
import { AutomationFlow } from "./automation-flow";
import { flowMeta, node, placed } from "./flow-story-helpers";

const meta = {
  parameters: flowMeta.parameters,
  decorators: flowMeta.decorators,
  beforeEach: flowMeta.beforeEach,
  title: "Components/Automations/Flow/Exact",
  component: AutomationFlow,
  tags: ["ai-generated"],
  args: {
    document: goodnightDocument,
    variant: "panel",
    headingLevel: 2,
    showHeading: true,
  },
} satisfies Meta<typeof AutomationFlow>;
export default meta;
type Story = StoryObj<typeof meta>;

export const RunReading: Story = {
  args: { historyEntry: goodnightGarage },
  play: async ({ canvas, canvasElement, userEvent: user }) => {
    await placed(canvasElement);
    await user.click(node(canvasElement, "garage-position"));
    const panel = await canvas.findByRole("region", {
      name: /^Read state: Read Garage door/u,
    });
    await expect(panel).not.toHaveTextContent("/position");
    await user.click(
      within(panel).getByRole("button", { name: "Technical details" })
    );
    const source = await within(panel).findByText(
      /"value_pointer": "\/position"/u
    );
    await expect(source).toBeVisible();
    await expect(source.tagName).toBe("PRE");
    await expect(
      panel.textContent?.replace(source.textContent ?? "", "")
    ).not.toContain("/position");
    await expect(
      within(panel).getByRole("link", { name: /Garage door/u })
    ).toHaveAttribute("href", `/entities/${entityId(706)}`);
  },
};

export const UnreachedAction: Story = {
  args: {
    document: hallwayDocument,
    historyEntry: hallwaySkipped,
    documentRevision: 3,
  },
  play: async ({ canvas, canvasElement, userEvent: user }) => {
    await placed(canvasElement);
    await user.click(node(canvasElement, "lamp-on"));
    const panel = within(
      await canvas.findByRole("region", { name: /^Action: Turn on/u })
    );
    await user.click(panel.getByRole("button", { name: "Technical details" }));
    await expect(
      panel.getByRole("link", { name: /Lamp power/u })
    ).toHaveAttribute("href", `/entities/${entityId(14)}`);
  },
};

export const StartAndAdmissionLinks: Story = {
  play: async ({ canvas, canvasElement, userEvent: user }) => {
    await placed(canvasElement);
    await user.click(
      await canvas.findByRole("article", { name: /^When: Button/u })
    );
    await user.click(
      await canvas.findByRole("button", { name: "Technical details" })
    );
    await expect(
      await canvas.findByRole("link", { name: /Button/u })
    ).toHaveAttribute("href", `/entities/${entityId(704)}`);
    await user.click(canvas.getByRole("button", { name: "Close" }));
    await user.click(node(canvasElement, "#admission"));
    await user.click(
      await canvas.findByRole("button", { name: "Technical details" })
    );
    await expect(
      await canvas.findByRole("link", { name: /Away mode/u })
    ).toHaveAttribute("href", `/entities/${entityId(713)}`);
  },
};
