import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, userEvent, waitFor, within } from "storybook/test";

import {
  goodnightDocument,
  hallwayDocument,
} from "../../../../.storybook/automation-graph-fixtures";
import {
  goodnightGarage,
  hallwayFailed,
  hallwaySucceeded,
} from "../../../../.storybook/automation-run-fixtures";
import { AutomationGraph } from "./automation-graph";
import { graphMeta, openDetails, phone } from "./graph-story-helpers";

const meta = {
  title: "Components/Automations/Graph/Examples/Run details",
  component: AutomationGraph,
  tags: ["ai-generated"],
  decorators: graphMeta.decorators,
  args: { document: hallwayDocument, headingLevel: 2 },
  beforeEach: graphMeta.beforeEach,
  parameters: {
    docs: {
      description: {
        component: "Pressing a reached card opens what its line leaves out.",
      },
    },
  },
} satisfies Meta<typeof AutomationGraph>;
export default meta;
type Story = StoryObj<typeof meta>;

/** A Command that worked: the card is silent, its details say how Hearth knows. */
export const WorkedCommand: Story = {
  name: "A Command that worked",
  args: { historyEntry: hallwaySucceeded },
  play: async ({ canvasElement }) => {
    const details = await openDetails(
      canvasElement,
      "Turn on Lamp power (Hallway lamp)"
    );
    await expect(details.getByText("How Hearth knows")).toBeVisible();
    await expect(details.getByText("Configured as")).toBeVisible();
    await expect(
      details.getByRole("link", { name: "Lamp power (Hallway lamp)" })
    ).toBeVisible();
    await userEvent.keyboard("{Escape}");
    await waitFor(() =>
      expect(
        within(canvasElement).getByRole("button", {
          name: "Details: Turn on Lamp power (Hallway lamp)",
        })
      ).toHaveFocus()
    );
  },
};

/** The failed Command's details keep the exact code the card leaves out. */
export const FailedCommand: Story = {
  name: "A failed Command",
  args: { historyEntry: hallwayFailed },
  play: async ({ canvasElement }) => {
    const details = await openDetails(
      canvasElement,
      "Turn on Lamp power (Hallway lamp)"
    );
    await expect(details.getByText("entity_unavailable")).toBeVisible();
    await expect(
      details.getByText("The device was unavailable, so nothing confirmed it")
    ).toBeVisible();
  },
};

/** A check's details name what was read, Entity included. */
export const Check: Story = {
  name: "A check",
  args: {
    document: goodnightDocument,
    detail: "every-step",
    historyEntry: goodnightGarage,
  },
  play: async ({ canvasElement }) => {
    const details = await openDetails(
      canvasElement,
      "Garage door (Garage door opener) is open"
    );
    await expect(
      details.getAllByRole("link", { name: "Garage door (Garage door opener)" })
        .length
    ).toBeGreaterThan(0);
    await expect(details.getByText(/was fully open/u)).toBeVisible();
  },
};

/** On a phone, details open as a bottom sheet. */
export const PhoneSheet: Story = {
  name: "On a phone",
  args: { historyEntry: hallwayFailed },
  globals: phone,
  play: async ({ canvasElement }) => {
    await openDetails(canvasElement, "Turn on Lamp power (Hallway lamp)");
    await expect(
      canvasElement.ownerDocument.querySelector('[data-placement="bottom"]')
    ).toBeVisible();
  },
};
