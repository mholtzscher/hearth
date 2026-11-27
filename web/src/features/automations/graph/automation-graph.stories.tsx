import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect } from "storybook/test";

import {
  automationGraphHandlers,
  fallbackDocument,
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

/** A schedule, an admission check, then a straight line of Steps, in household words. */
export const Hallway: Story = {
  play: async ({ canvas }) => {
    await expect(
      await canvas.findByRole("region", { name: "Hallway light at dusk" })
    ).toBeVisible();
    await expect(await canvas.findByText(/Tell Household/u)).toBeVisible();
    await expect(canvas.getByText("Every day at 5:30 PM")).toBeVisible();
    await expect(
      canvas.getByRole("link", { name: "Lamp brightness (Hallway lamp)" })
    ).toBeVisible();
    await expect(canvas.getByText("No: nothing happens")).toBeVisible();
  },
};

export const HallwayPhone: Story = {
  globals: phone,
  play: async ({ canvas, canvasElement }) => {
    await expect(await canvas.findByText(/Tell Household/u)).toBeVisible();
    await expectNoHorizontalOverflow(canvasElement);
  },
};

/** An Observation Trigger and an If with a nested If on its No side. */
export const Porch: Story = {
  args: { document: porchDocument },
  play: async ({ canvas }) => {
    await expect(
      await canvas.findByRole("link", { name: "Motion (Porch sensor)" })
    ).toBeVisible();
    await expect(await canvas.findByText(/is below 10\slx/u)).toBeVisible();
    await expect(canvas.getByRole("list", { name: "No" })).toBeVisible();
    await expect(canvas.getByText("No: carry on")).toBeVisible();
  },
};

export const PorchPhone: Story = {
  args: { document: porchDocument },
  globals: phone,
  play: async ({ canvas, canvasElement }) => {
    await canvas.findByText(/is below 10\slx/u);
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
    await expect(
      await canvas.findByText(/to heat at 19\s°C and cool at 24\s°C/u)
    ).toBeVisible();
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
        "end",
      ])
    );
  },
};

export const GoodnightPhone: Story = {
  args: { document: goodnightDocument },
  globals: phone,
  play: async ({ canvas, canvasElement }) => {
    await canvas.findByText(/to heat at 19\s°C and cool at 24\s°C/u);
    await expectNoHorizontalOverflow(canvasElement);
  },
};

/** The same routine exactly as configured, as a page will offer it. */
export const GoodnightExactWording: Story = {
  args: { document: goodnightDocument, wording: "exact" },
  play: async ({ canvas }) => {
    await canvas.findAllByRole("link", {
      name: "Front door (Front door lock)",
    });
    await expect(
      canvas.getByText(/schedule 30 22 \* \* \* \(household timezone\)/u)
    ).toBeVisible();
    await expect(canvas.getAllByText("Then · true").length).toBeGreaterThan(1);
  },
};

/** Parts with no household form keep their exact wording inside plain mode. */
export const PlainWithFallback: Story = {
  args: { document: fallbackDocument },
  play: async ({ canvas }) => {
    await expect(
      await canvas.findByRole("link", { name: "Lamp power (Hallway lamp)" })
    ).toBeVisible();
    await expect(canvas.getByText("Turn on", { exact: false })).toBeVisible();
    await expect(canvas.getByText("vars.reading")).toBeVisible();
    await expect(
      canvas.getByRole("link", { name: "Lamp color (Hallway lamp)" })
    ).toBeVisible();
    await expect(canvas.getByText(/position_seconds/u)).toBeVisible();
    await expect(canvas.getByText(/Reading mode/u)).toBeVisible();
  },
};

/** No Triggers and no Conditions: the start says how it can run. */
export const ManualOnly: Story = {
  args: { document: manualDocument },
  play: async ({ canvas }) => {
    await expect(
      canvas.getByText(
        "Only when someone starts it, or another Automation runs it"
      )
    ).toBeVisible();
    await canvas.findByText(/Turn on/u);
    await expect(canvas.queryByText("Only if")).not.toBeInTheDocument();
  },
};
