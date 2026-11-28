import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, userEvent, waitFor, within } from "storybook/test";

import {
  goodnightDocument,
  hallwayDocument,
} from "../../../../.storybook/automation-graph-fixtures";
import {
  goodnightGarage,
  goodnightGarageStopped,
  goodnightLockFailed,
  goodnightRunning,
} from "../../../../.storybook/automation-run-fixtures";
import { expectNoHorizontalOverflow } from "../../../../.storybook/play";
import { AutomationGraph } from "./automation-graph";
import {
  expectLaneFork,
  graphMeta,
  findLine,
  foldControl,
  forkIds,
  graphOf,
  node,
  phone,
  pressFold,
  stackedRails,
} from "./graph-story-helpers";

const meta = {
  title: "Components/Automations/Graph/Examples/Summary",
  component: AutomationGraph,
  tags: ["ai-generated"],
  decorators: graphMeta.decorators,
  args: { document: hallwayDocument, headingLevel: 2 },
  beforeEach: graphMeta.beforeEach,
  parameters: {
    docs: {
      description: {
        component:
          "A long plan or Run in Summary: checks and runs of like actions fold.",
      },
    },
  },
} satisfies Meta<typeof AutomationGraph>;
export default meta;
type Story = StoryObj<typeof meta>;

/**
 * Thirty Steps open in Summary: every check folds to one node with a line per
 * side, and the three lights going off fold into one action.
 */
export const Plan: Story = {
  name: "Plan",
  args: { document: goodnightDocument },
  play: async ({ canvas, canvasElement }) => {
    await canvas.findByText(/^Yes: close Garage door/u);
    await expect(
      canvas.getByRole("button", { name: "Summary", pressed: true })
    ).toBeVisible();
    // Only the admission check stays a fork; it costs no height.
    await expect(forkIds(canvasElement)).toStrictEqual(["#admission"]);
    await expect(
      canvasElement.querySelectorAll('[data-slot="graph-node"]')
    ).toHaveLength(14);
    await expect(
      graphOf(canvasElement).getBoundingClientRect().height
    ).toBeLessThanOrEqual(1800);
  },
};

/**
 * On a phone, Summary is one clean column. An opened check with Steps on one
 * side keeps its fork, its empty side running down a lane.
 */
export const PlanPhone: Story = {
  name: "Plan on a phone",
  args: { document: goodnightDocument },
  globals: phone,
  play: async ({ canvas, canvasElement }) => {
    await canvas.findByText(/^Yes: close Garage door/u);
    await expect(stackedRails(canvasElement)).toBe(0);
    await expect(
      graphOf(canvasElement).getBoundingClientRect().height
    ).toBeLessThanOrEqual(2000);
    await expectNoHorizontalOverflow(canvasElement);
    await pressFold(canvasElement, "garage-open", "Collapse");
    // Opened, its Steps on one side keep the fork: they stay on the line and "No" takes a lane.
    await expectLaneFork(canvasElement, "garage-open");
    await expect(stackedRails(canvasElement)).toBe(0);
    await expectNoHorizontalOverflow(canvasElement);
  },
};

/** One check opened in place; the check inside it stays folded. */
export const CheckOpened: Story = {
  name: "A check opened",
  args: { document: goodnightDocument },
  play: async ({ canvas, canvasElement }) => {
    await canvas.findByText(/^Yes: close Garage door/u);
    const folded = foldControl(
      canvasElement,
      "garage-open"
    )?.getBoundingClientRect();
    await pressFold(canvasElement, "garage-open", "Collapse");
    await expect(forkIds(canvasElement)).toStrictEqual([
      "#admission",
      "garage-open",
    ]);
    // The control keeps its size when its word changes.
    const opened = foldControl(
      canvasElement,
      "garage-open"
    )?.getBoundingClientRect();
    await expect([opened?.width, opened?.height]).toStrictEqual([
      folded?.width,
      folded?.height,
    ]);
    await expect(
      foldControl(canvasElement, "garage-still-open")
    ).toHaveTextContent("Expand");
    await pressFold(canvasElement, "garage-open", "Expand");
    await expect(forkIds(canvasElement)).toStrictEqual(["#admission"]);
  },
};

/** A check opened inside an opened check; nothing else opens. */
export const NestedCheckOpened: Story = {
  name: "A nested check opened",
  args: { document: goodnightDocument },
  play: async ({ canvas, canvasElement }) => {
    await canvas.findByText(/^Yes: close Garage door/u);
    await pressFold(canvasElement, "garage-open", "Collapse");
    await pressFold(canvasElement, "garage-still-open", "Collapse");
    await expect(forkIds(canvasElement)).toStrictEqual([
      "#admission",
      "garage-open",
      "garage-still-open",
    ]);
  },
};

/** "Turn off 3 things" opened into its three actions. */
export const ActionGroupOpened: Story = {
  name: "An action group opened",
  args: { document: goodnightDocument },
  play: async ({ canvas, canvasElement }) => {
    await expect(await canvas.findByText("Turn off 3 things")).toBeVisible();
    await pressFold(canvasElement, "#group/living-off", "Collapse");
    await expect(
      ["living-off", "kitchen-off", "tv-off"].map(
        (id) => node(canvasElement, id).dataset.nodeId
      )
    ).toStrictEqual(["living-off", "kitchen-off", "tv-off"]);
    await expect(
      canvas.queryByText("Turn off 3 things")
    ).not.toBeInTheDocument();
  },
};

/** The garage Run in Summary: each folded check gives its answer and the side it took. */
export const GarageRun: Story = {
  name: "Run: garage open",
  args: { document: goodnightDocument, historyEntry: goodnightGarage },
  play: async ({ canvasElement }) => {
    await findLine(canvasElement, "garage-open", "Yes · was fully open");
    const sides = node(canvasElement, "garage-open").querySelectorAll("li");
    await expect(sides[0]).toHaveAttribute("data-taken", "taken");
    await expect(sides[0]).toHaveTextContent(/\(taken\)$/u);
    await expect(sides[1]).toHaveAttribute("data-taken", "not-taken");
    // The path runs straight through the folded check to the next node.
    await expect(
      canvasElement.querySelector(
        '[data-slot="graph-sequence-item"]:has(> [data-node-id="#group/living-off"])'
      )
    ).toHaveAttribute("data-taken", "taken");
    await expect(
      canvasElement.querySelector('[data-slot="graph-jump"]')
    ).toBeNull();
  },
};

/** Locking failed: everything after it folds into one stub, which Show them opens. */
export const FailedAtLock: Story = {
  name: "Run: failed at the lock",
  args: { document: goodnightDocument, historyEntry: goodnightLockFailed },
  play: async ({ canvas, canvasElement }) => {
    await findLine(canvasElement, "lock", "Failed: the device was unavailable");
    await expect(canvas.getByText("Not reached: 28 more steps")).toBeVisible();
    await userEvent.click(canvas.getByRole("button", { name: "Show them" }));
    await waitFor(() =>
      expect(node(canvasElement, "lock-check")).toHaveFocus()
    );
    await expect(canvas.queryByText(/^Not reached:/u)).not.toBeInTheDocument();
    await userEvent.click(
      canvas.getByRole("button", { name: "Jump to where it stopped" })
    );
    await expect(
      within(node(canvasElement, "lock")).getByRole("button", {
        name: "Details: Lock Front door (Front door lock)",
      })
    ).toHaveFocus();
  },
};

/**
 * Hearth restarted during the wait inside the garage check: Summary opens down
 * to it and keeps it open, and each level's unreached rest folds.
 */
export const StoppedInsideCheck: Story = {
  name: "Run: stopped inside a check",
  args: { document: goodnightDocument, historyEntry: goodnightGarageStopped },
  play: async ({ canvas, canvasElement }) => {
    await findLine(canvasElement, "garage-wait", "Stopped: Hearth restarted");
    await expect(forkIds(canvasElement)).toStrictEqual([
      "#admission",
      "garage-open",
    ]);
    // Where it stopped cannot be folded away while the Run is drawn.
    await expect(foldControl(canvasElement, "garage-open")).toBeNull();
    await expect(canvas.getByText("Not reached: 2 more steps")).toBeVisible();
    await userEvent.click(
      canvas.getByRole("button", { name: "Jump to where it stopped" })
    );
    await expect(
      within(node(canvasElement, "garage-wait")).getByRole("button", {
        name: "Details: Wait 30 seconds",
      })
    ).toHaveFocus();
  },
};

/** Tonight's Run, waiting after closing the garage: the running step stays expanded. */
export const RunInProgress: Story = {
  name: "Run in progress",
  args: { document: goodnightDocument, historyEntry: goodnightRunning },
  play: async ({ canvas, canvasElement }) => {
    await canvas.findByText(/^Waiting until \d/u);
    await expect(forkIds(canvasElement)).toContain("garage-open");
    await expect(canvas.queryByText(/^Not reached:/u)).not.toBeInTheDocument();
    await userEvent.click(
      canvas.getByRole("button", { name: "Jump to where it is" })
    );
    await expect(
      within(node(canvasElement, "garage-wait")).getByRole("button", {
        name: "Details: Wait 30 seconds",
      })
    ).toHaveFocus();
  },
};
