import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect } from "storybook/test";

import {
  automationGraphHandlers,
  goodnightDocument,
  hallwayDocument,
  manualDocument,
  porchDocument,
  porchOffAutomationId,
} from "../../../../.storybook/automation-graph-fixtures";
import { expectNoHorizontalOverflow } from "../../../../.storybook/play";
import { AutomationGraph } from "./automation-graph";

const phone = { viewport: { value: "phone", isRotated: false } };

const meta = {
  title: "Components/AutomationGraph",
  component: AutomationGraph,
  tags: ["ai-generated"],
  decorators: [
    (Story) => (
      <div className="max-tablet:px-5 px-7 py-6">
        <Story />
      </div>
    ),
  ],
  args: { document: hallwayDocument, headingLevel: 2 },
  beforeEach: ({ msw }) => {
    msw.use(...automationGraphHandlers());
  },
} satisfies Meta<typeof AutomationGraph>;
export default meta;
type Story = StoryObj<typeof meta>;

/** A cron Trigger, an admission check, then a straight line of Steps. */
export const Hallway: Story = {
  play: async ({ canvas }) => {
    await expect(
      await canvas.findByRole("region", { name: "Hallway light at dusk" })
    ).toBeVisible();
    const lamp = await canvas.findAllByRole("link", {
      name: "Lamp power (Hallway lamp)",
    });
    await expect(lamp.length).toBeGreaterThan(1);
    await expect(await canvas.findByText("Household")).toBeVisible();
    await expect(canvas.getByText("No Run starts.")).toBeVisible();
  },
};

export const HallwayPhone: Story = {
  globals: phone,
  play: async ({ canvas, canvasElement }) => {
    await canvas.findAllByRole("link", { name: "Lamp power (Hallway lamp)" });
    await expect(await canvas.findByText("Household")).toBeVisible();
    await expectNoHorizontalOverflow(canvasElement);
  },
};

/** An Observation Trigger and an If with a nested If on its else side. */
export const Porch: Story = {
  args: { document: porchDocument },
  play: async ({ canvas }) => {
    await expect(
      await canvas.findByRole("link", { name: "Motion (Porch sensor)" })
    ).toBeVisible();
    await expect(
      canvas.getByRole("list", { name: "Else · false" })
    ).toBeVisible();
    await expect(
      canvas.getByText("No Else; continue when false.")
    ).toBeVisible();
  },
};

export const PorchPhone: Story = {
  args: { document: porchDocument },
  globals: phone,
  play: async ({ canvas, canvasElement }) => {
    await canvas.findByRole("link", { name: "Motion (Porch sensor)" });
    await expectNoHorizontalOverflow(canvasElement);
  },
};

/** Two Triggers, an admission check, nine checks nested three deep, and every node kind. */
export const Goodnight: Story = {
  args: { document: goodnightDocument },
  play: async ({ canvas, canvasElement }) => {
    await expect(
      await canvas.findByRole("link", { name: "Porch light off" })
    ).toHaveAttribute("href", `/automations/${porchOffAutomationId}`);
    await canvas.findAllByRole("link", { name: "Lock (Front door lock)" });
    await expect(
      canvasElement.querySelectorAll('[data-slot="graph-fork"]')
    ).toHaveLength(10);
    await expect(
      new Set(
        [
          ...canvasElement.querySelectorAll<HTMLElement>(
            '[data-slot="graph-node"]'
          ),
        ].map((node) => node.dataset.kind)
      )
    ).toStrictEqual(
      new Set([
        "start",
        "check",
        "action",
        "wait",
        "message",
        "automation",
        "data",
        "stop",
        "end",
      ])
    );
  },
};

export const GoodnightPhone: Story = {
  args: { document: goodnightDocument },
  globals: phone,
  play: async ({ canvas, canvasElement }) => {
    await canvas.findByRole("link", { name: "Porch light off" });
    await expectNoHorizontalOverflow(canvasElement);
  },
};

/** No Triggers and no Conditions: the start says it runs only when started. */
export const ManualOnly: Story = {
  args: { document: manualDocument },
  play: async ({ canvas }) => {
    await expect(
      canvas.getByText("Manual only · no automatic Triggers")
    ).toBeVisible();
    await canvas.findByRole("link", { name: "TV (TV plug)" });
    await expect(canvas.queryByText("Only if")).not.toBeInTheDocument();
  },
};
