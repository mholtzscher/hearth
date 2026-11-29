import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect } from "storybook/test";

import {
  fallbackDocument,
  goodnightDocument,
  hallwayDocument,
  manualDocument,
  porchDocument,
  porchOffAutomationId,
} from "../../../../.storybook/automation-graph-fixtures";
import { expectNoHorizontalOverflow } from "../../../../.storybook/play";
import { AutomationGraph } from "./automation-graph";
import { graphMeta, phone } from "./graph-story-helpers";

const meta = {
  title: "Components/Automations/Graph/Examples/Plans",
  component: AutomationGraph,
  tags: ["ai-generated"],
  decorators: graphMeta.decorators,
  args: { document: hallwayDocument, headingLevel: 2 },
  beforeEach: graphMeta.beforeEach,
  parameters: {
    docs: {
      description: {
        component:
          "Realistic Automations drawn as plans, in household words unless noted.",
      },
    },
  },
} satisfies Meta<typeof AutomationGraph>;
export default meta;
type Story = StoryObj<typeof meta>;

/** A schedule, an admission check, then a straight line of Steps, in household words. */
export const Hallway: Story = {
  name: "Hallway",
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
    // Four Steps: too short for Summary, so it offers no choice.
    await expect(
      canvas.queryByRole("group", { name: "Graph detail" })
    ).not.toBeInTheDocument();
  },
};

export const HallwayPhone: Story = {
  name: "Hallway on a phone",
  globals: phone,
  play: async ({ canvas, canvasElement }) => {
    await expect(await canvas.findByText(/Tell Household/u)).toBeVisible();
    await expectNoHorizontalOverflow(canvasElement);
  },
};

/** An Observation Trigger and an If with a nested If on its No side. */
export const Porch: Story = {
  name: "Porch",
  args: { document: porchDocument },
  play: async ({ canvas, canvasElement }) => {
    await expect(
      await canvas.findByRole("link", { name: "Motion (Porch sensor)" })
    ).toBeVisible();
    await expect(await canvas.findByText(/is below 10\slx/u)).toBeVisible();
    await expect(canvas.getByRole("list", { name: "No" })).toBeVisible();
    await expect(canvas.getByText("No: carry on")).toBeVisible();
    await expect(
      canvas.queryByRole("group", { name: "Graph detail" })
    ).not.toBeInTheDocument();
    await expect(
      canvasElement.querySelector('[data-slot="graph-node-sides"]')
    ).toBeNull();
  },
};

export const PorchPhone: Story = {
  name: "Porch on a phone",
  args: { document: porchDocument },
  globals: phone,
  play: async ({ canvas, canvasElement }) => {
    await canvas.findByText(/is below 10\slx/u);
    await expectNoHorizontalOverflow(canvasElement);
  },
};

/** Two Triggers, an admission check, nine checks nested three deep, and every node kind. */
export const Goodnight: Story = {
  name: "Goodnight",
  args: { document: goodnightDocument, detail: "every-step" },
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
  name: "Goodnight on a phone",
  args: { document: goodnightDocument, detail: "every-step" },
  globals: phone,
  play: async ({ canvas, canvasElement }) => {
    await canvas.findByText(/to heat at 19\s°C and cool at 24\s°C/u);
    await expectNoHorizontalOverflow(canvasElement);
  },
};

/** The same routine exactly as configured, as a page will offer it. */
export const GoodnightExactWording: Story = {
  name: "Goodnight in exact wording",
  args: { document: goodnightDocument, detail: "every-step", wording: "exact" },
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
  name: "Exact wording where plain has none",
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
  name: "Manual only",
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
