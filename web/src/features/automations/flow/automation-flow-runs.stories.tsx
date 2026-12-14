import type { Meta, StoryObj } from "@storybook/react-vite";
import { useState } from "react";
import { expect, userEvent, waitFor, within } from "storybook/test";

import {
  goodnightDocument,
  hallwayDocument,
  porchDocument,
} from "../../../../.storybook/automation-graph-fixtures";
import {
  goodnightCold,
  goodnightGarage,
  goodnightInterrupted,
  goodnightLockFailed,
  goodnightManual,
  hallwayFailed,
  hallwayManual,
  hallwayOlderRevision,
  hallwayRunning,
  hallwaySkipped,
  hallwaySucceeded,
  porchDark,
  porchLight,
} from "../../../../.storybook/automation-run-fixtures";
import { expectNoHorizontalOverflow } from "../../../../.storybook/play";
import { Button } from "../../../components/button";
import { AutomationFlow } from "./automation-flow";
import {
  afterPaint,
  expectOutcome,
  flowMeta,
  lineInto,
  node,
  phone,
  placed,
  summary,
} from "./flow-story-helpers";

const meta = {
  title: "Components/Automations/Flow/Runs",
  component: AutomationFlow,
  tags: ["ai-generated"],
  decorators: flowMeta.decorators,
  beforeEach: flowMeta.beforeEach,
  args: {
    document: hallwayDocument,
    variant: "panel",
    headingLevel: 2,
    showHeading: true,
  },
  parameters: {
    ...flowMeta.parameters,
    docs: {
      description: {
        component:
          "Retained Runs and Skips drawn on the definition they ran on: the path taken is orange, and card borders show outcomes. Select a card for the evidence.",
      },
    },
  },
} satisfies Meta<typeof AutomationFlow>;
export default meta;
type Story = StoryObj<typeof meta>;

const expectBorder = async (
  card: HTMLElement,
  tone: "success" | "warn" | "error" | "info" | "gray-4" | "violet"
) => {
  const sample = card.ownerDocument.createElement("span");
  sample.style.color =
    tone === "gray-4" || tone === "violet"
      ? `var(--${tone})`
      : `color-mix(in srgb, var(--${tone}) ${tone === "success" ? 45 : 65}%, var(--gray-4))`;
  card.ownerDocument.body.append(sample);
  const expected = getComputedStyle(sample).color;
  sample.remove();
  await waitFor(() => {
    expect(getComputedStyle(card).borderColor).toBe(expected);
    expect(getComputedStyle(card).borderStyle).toBe("solid");
  });
};

const runs = [undefined, hallwaySucceeded, hallwayFailed, hallwayRunning];

const SwitchingRuns = () => {
  const [index, setIndex] = useState(0);
  return (
    <div className="flex h-full flex-col">
      <Button onClick={() => setIndex((index + 1) % runs.length)}>
        Next Run
      </Button>
      <AutomationFlow
        document={hallwayDocument}
        variant="panel"
        historyEntry={runs[index]}
      />
    </div>
  );
};

// The summary moves the whole canvas. Compare each card to the same graph origin.
const geometry = (root: HTMLElement) => {
  const origin = node(root, "#start").getBoundingClientRect();
  const nodes = root.querySelectorAll<HTMLElement>("[data-node-id]");
  return Array.from(nodes, (card) => {
    const { x, y, width, height } = card.getBoundingClientRect();
    return {
      id: card.dataset.nodeId,
      x: x - origin.x,
      y: y - origin.y,
      width,
      height,
      text: card.textContent,
    };
  });
};

export const StableRunLayout: Story = {
  tags: ["!dev", "!manifest"],
  render: () => <SwitchingRuns />,
  play: async ({ canvas, canvasElement }) => {
    await placed(canvasElement);
    await canvas.findByRole("article", { name: "Action: Lamp power, Turn on" });
    await waitFor(() => {
      const end = node(canvasElement, "#end").getBoundingClientRect();
      const last = node(canvasElement, "tell").getBoundingClientRect();
      expect(end.top).toBeGreaterThan(last.bottom);
    });
    await afterPaint();
    const plan = geometry(canvasElement);
    await expect(plan).toHaveLength(8);
    const expectNextRunLayout = async (
      state: "done" | "not-reached" | "running"
    ) => {
      await userEvent.click(canvas.getByRole("button", { name: "Next Run" }));
      await waitFor(() =>
        expect(node(canvasElement, "settle")).toHaveAttribute(
          "data-state",
          state
        )
      );
      await afterPaint();
      await expect(geometry(canvasElement)).toEqual(plan);
      await expect(
        canvasElement.querySelector('[data-slot="flow-run-line"]')
      ).toBeNull();
    };
    await expectNextRunLayout("done");
    await expectNextRunLayout("not-reached");
    await expectNextRunLayout("running");
  },
};

/** A completed Run distinguishes matching State reports from accepted messages. */
export const HallwaySucceeded: Story = {
  name: "Hallway · succeeded",
  args: { historyEntry: hallwaySucceeded },
  play: async ({ canvas, canvasElement }) => {
    await placed(canvasElement);
    await waitFor(() =>
      expect(summary(canvasElement)).toMatch(
        /· Finished\. 4 of 4 steps ran\.$/u
      )
    );
    await expectOutcome(
      canvasElement,
      "settle",
      /^Wait: 10 minutes, Wait ended at (?:5|17):40:04/u
    );
    await expectOutcome(
      canvasElement,
      "tell",
      /, Message accepted · delivery unknown$/u
    );
    await expectBorder(node(canvasElement, "lamp-on"), "success");
    await expectBorder(node(canvasElement, "tell"), "warn");
    await expect(
      await canvas.findByRole("article", {
        name: "Action: Lamp power, Turn on, Matching state reported",
      })
    ).toHaveAttribute("data-state", "done");
    await expect(lineInto(canvasElement, "lamp-on", "settle")).toBe("taken");
  },
};

/** Pressing a reached card shows its Run details in the panel. */
export const HallwayDetails: Story = {
  name: "Hallway · Run details",
  args: { historyEntry: hallwaySucceeded },
  play: async ({ canvas, canvasElement }) => {
    await placed(canvasElement);
    await userEvent.click(node(canvasElement, "lamp-on"));
    const panel = await canvas.findByRole("region", {
      name: /Lamp power/u,
    });
    const details = within(panel);
    await expect(details.getByText("Matching state reported")).toBeVisible();
    await expect(details.getByText("2 s")).toBeVisible();
    const toggle = details.getByRole("button", { name: "Technical details" });
    await expect(toggle).toHaveAttribute("aria-expanded", "false");
    await userEvent.click(toggle);
    await expect(await details.findByText(/parameters/u)).toBeVisible();
  },
};

/** The lamp was already on: the Only if said no and nothing ran. */
export const HallwaySkipped: Story = {
  name: "Hallway · skipped",
  args: { historyEntry: hallwaySkipped, documentRevision: 3 },
  play: async ({ canvas, canvasElement }) => {
    await expectOutcome(canvasElement, "#admission", /, No · was on$/u);
    await expect(node(canvasElement, "lamp-on")).toHaveAttribute(
      "data-state",
      "not-reached"
    );
    await expect(
      canvas.getByRole("article", { name: "Wait: 10 minutes, not reached" })
    ).toBeVisible();
    await expect(lineInto(canvasElement, "#admission", "#skip")).toBe("taken");
  },
};

/** A Skip from an older revision explains why its Steps are missing. */
export const HallwayOldSkip: Story = {
  name: "Hallway · skip from an older revision",
  args: { historyEntry: hallwaySkipped, documentRevision: 99 },
  play: async ({ canvasElement }) => {
    await placed(canvasElement);
    await expect(node(canvasElement, "#end")).toHaveTextContent("No steps ran");
    await expect(node(canvasElement, "#end")).toHaveTextContent(
      "History saved only the triggers and the Only if check for this version."
    );
  },
};

/** The first Command failed; nothing after it ran. */
export const HallwayFailed: Story = {
  name: "Hallway · failed",
  args: { historyEntry: hallwayFailed },
  play: async ({ canvas, canvasElement }) => {
    await expectOutcome(
      canvasElement,
      "lamp-on",
      /, Failed: the device was unavailable$/u
    );
    await expect(
      canvas.getByRole("button", { name: "Jump to where it stopped" })
    ).toBeVisible();
    await expectOutcome(canvasElement, "settle", /, not reached$/u);
    await expectBorder(node(canvasElement, "lamp-on"), "error");
    await expect(
      getComputedStyle(node(canvasElement, "settle")).borderStyle
    ).toBe("dashed");
    await expect(lineInto(canvasElement, "lamp-on", "settle")).toBe(
      "not-taken"
    );
  },
};

/** Started by hand and still waiting; the inspector shows elapsed time. */
export const HallwayRunning: Story = {
  name: "Hallway · running",
  args: { historyEntry: hallwayRunning },
  play: async ({ canvas, canvasElement }) => {
    await expectOutcome(
      canvasElement,
      "settle",
      /^Wait: 10 minutes, Waiting until 5:06\sAM$/u
    );
    await expectBorder(node(canvasElement, "settle"), "info");
    await expectBorder(node(canvasElement, "dim"), "gray-4");
    await expect(node(canvasElement, "settle")).toHaveAttribute(
      "data-state",
      "running"
    );
    await expect(
      canvas.getByRole("button", { name: "Jump to where it is" })
    ).toBeVisible();
    await expect(
      await canvas.findByRole("article", {
        name: "Action: Lamp brightness, Set brightness to 40 %, not yet",
      })
    ).toHaveAttribute("data-state", "upcoming");
    await userEvent.click(node(canvasElement, "settle"));
    await expect(
      await canvas.findByText(/^Waiting until 5:06\sAM$/u)
    ).toBeVisible();
    await expect(await canvas.findByText("4 min 26 s elapsed")).toBeVisible();
  },
};

export const HallwayStartedByHand: Story = {
  name: "Hallway · started by hand",
  args: { historyEntry: hallwayManual },
  play: async ({ canvasElement }) => {
    await expectOutcome(canvasElement, "#admission", /, Yes · was off$/u);
    await expect(summary(canvasElement)).toMatch(/^Started by hand · /u);
    await expectOutcome(canvasElement, "#start", /, not reached$/u);
    await expect(node(canvasElement, "#start")).toHaveAttribute(
      "data-state",
      "not-reached"
    );
    await waitFor(() =>
      expect(lineInto(canvasElement, "#start", "#admission")).toBe("not-taken")
    );
  },
};

/** A Run from an older revision draws that revision's snapshot. */
export const HallwayOlderRevision: Story = {
  name: "Hallway · from an older revision",
  args: { historyEntry: hallwayOlderRevision },
  play: async ({ canvas, canvasElement }) => {
    await expect(
      await canvas.findByRole("article", {
        name: /^Wait: 5 minutes, Wait ended at (?:1|13):35:04/u,
      })
    ).toBeVisible();
    await expect(
      canvasElement.querySelector('[data-node-id="dim"]')
    ).toBeNull();
    await userEvent.click(node(canvasElement, "settle"));
    const panel = await canvas.findByRole("region", { name: /Wait/u });
    await expect(
      within(panel).getByText(/^Wait ended at (?:1|13):35:04/u)
    ).toBeVisible();
    await expect(panel).toHaveTextContent(/Started .*(?:1|13):30:04/u);
    await expect(panel).not.toHaveTextContent(/Elapsed|Waited/u);
  },
};

/** Dark outside: the Yes side ran. */
export const PorchYes: Story = {
  name: "Porch · yes",
  args: { document: porchDocument, historyEntry: porchDark },
  play: async ({ canvasElement }) => {
    await expectOutcome(canvasElement, "dark", /, Yes · was 4\slx$/u);
    await expect(lineInto(canvasElement, "dark", "porch-on")).toBe("taken");
    await expect(lineInto(canvasElement, "dark", "locked-up")).toBe(
      "not-taken"
    );
  },
};

/** Light outside with the house locked: the No side sent the message. */
export const PorchNo: Story = {
  name: "Porch · no",
  args: { document: porchDocument, historyEntry: porchLight },
  play: async ({ canvasElement }) => {
    await expectOutcome(canvasElement, "dark", /, No · was 40\slx$/u);
    await expect(node(canvasElement, "motion-alert")).toHaveAttribute(
      "data-state",
      "done"
    );
    await expect(lineInto(canvasElement, "dark", "locked-up")).toBe("taken");
  },
};

export const GoodnightGarageOpen: Story = {
  name: "Goodnight · garage open",
  args: { document: goodnightDocument, historyEntry: goodnightGarage },
  play: async ({ canvasElement }) => {
    await expectOutcome(
      canvasElement,
      "garage-open",
      /, Yes · was fully open$/u
    );
    await expect(node(canvasElement, "garage-alert")).toHaveAttribute(
      "data-state",
      "done"
    );
  },
};

export const GoodnightFailedAtLock: Story = {
  name: "Goodnight · failed at the lock",
  args: { document: goodnightDocument, historyEntry: goodnightLockFailed },
  play: async ({ canvasElement }) => {
    await expectOutcome(
      canvasElement,
      "lock",
      /, Failed: the device was unavailable$/u
    );
    await expect(node(canvasElement, "goodnight")).toHaveAttribute(
      "data-state",
      "not-reached"
    );
  },
};

export const GoodnightSecondChoice: Story = {
  name: "Goodnight · second choice",
  args: { document: goodnightDocument, historyEntry: goodnightCold },
  play: async ({ canvasElement }) => {
    await expectOutcome(canvasElement, "heating", /, Matched · was 3\s°C$/u);
    const nightly = "#start/trigger/nightly";
    const bedside = "#start/trigger/bedside";
    await expectOutcome(canvasElement, nightly, /, Matched$/u);
    await expect(node(canvasElement, bedside)).toHaveAttribute(
      "data-state",
      "not-reached"
    );
    await waitFor(() => {
      expect(lineInto(canvasElement, nightly, "#start/join")).toBe("taken");
      expect(lineInto(canvasElement, bedside, "#start/join")).toBe("not-taken");
      expect(lineInto(canvasElement, "heating", "heat-high")).toBe("not-taken");
      expect(lineInto(canvasElement, "heating", "heat-mid")).toBe("taken");
      expect(lineInto(canvasElement, "heating", "heat-low")).toBe("not-taken");
    });
    await userEvent.click(node(canvasElement, "heating"));
    const panel = await within(canvasElement).findByRole("region", {
      name: /Choose/u,
    });
    await waitFor(() =>
      expect(panel).toHaveTextContent(/below 8 °C.*was 3 °C/u)
    );
    await expect(panel).not.toHaveTextContent("8000");
  },
};

export const GoodnightManualBypass: Story = {
  name: "Goodnight · by hand, Only if bypassed",
  args: { document: goodnightDocument, historyEntry: goodnightManual },
  play: async ({ canvasElement }) => {
    await expectOutcome(
      canvasElement,
      "#admission",
      /, Not checked: started by hand$/u
    );
    await expect(summary(canvasElement)).toMatch(/^Started by hand · /u);
  },
};

export const GoodnightInterrupted: Story = {
  name: "Goodnight · interrupted",
  args: { document: goodnightDocument, historyEntry: goodnightInterrupted },
  play: async ({ canvas, canvasElement }) => {
    await expectOutcome(
      canvasElement,
      "settle",
      /, Stopped: Hearth restarted$/u
    );
    await expectBorder(node(canvasElement, "settle"), "warn");
    const jump = await canvas.findByRole("button", {
      name: "Jump to where it stopped",
    });
    await expect(jump).toBeVisible();
    await userEvent.click(jump);
    await expectBorder(node(canvasElement, "settle"), "violet");
  },
};

export const GoodnightOnAPhone: Story = {
  name: "Goodnight · failed, on a phone",
  args: { document: goodnightDocument, historyEntry: goodnightLockFailed },
  globals: phone,
  play: async ({ canvasElement }) => {
    await expectOutcome(
      canvasElement,
      "lock",
      /, Failed: the device was unavailable$/u
    );
    await userEvent.click(node(canvasElement, "lock"));
    const sheet = await within(canvasElement.ownerDocument.body).findByRole(
      "dialog"
    );
    const details = within(sheet);
    await expect(
      details.getByText("Failed: the device was unavailable")
    ).toBeVisible();
    const toggle = details.getByRole("button", { name: "Technical details" });
    await expect(toggle.getBoundingClientRect().height).toBeGreaterThanOrEqual(
      44
    );
    await userEvent.click(toggle);
    await expect(await details.findByText(/entity_unavailable/u)).toBeVisible();
    await expect(sheet.scrollWidth).toBeLessThanOrEqual(sheet.clientWidth);
    await expectNoHorizontalOverflow(canvasElement);
  },
};
