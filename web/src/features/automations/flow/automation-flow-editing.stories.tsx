import type { Meta, StoryObj } from "@storybook/react-vite";
import { useState } from "react";
import type { ComponentProps } from "react";
import { expect, fn, userEvent, waitFor, within } from "storybook/test";

import {
  hallwayDocument,
  porchDocument,
} from "../../../../.storybook/automation-graph-fixtures";
import { AutomationFlow } from "./automation-flow";
import { cards, flowMeta, node, phone, placed } from "./flow-story-helpers";

const meta = {
  title: "Components/Automations/Flow/Editing",
  component: AutomationFlow,
  tags: ["ai-generated"],
  decorators: flowMeta.decorators,
  beforeEach: flowMeta.beforeEach,
  args: {
    document: hallwayDocument,
    variant: "panel",
    mode: "edit",
    onChange: fn(),
    headingLevel: 2,
    showHeading: true,
  },
  parameters: {
    docs: {
      description: {
        component:
          "Editing on the canvas: + inserts, dragging moves, and the panel beside a card edits it. Every edit is validated.",
      },
    },
  },
} satisfies Meta<typeof AutomationFlow>;
export default meta;
type Story = StoryObj<typeof meta>;

/** A host that renders again on every validity report, with a new callback each time. */
const RerenderingHost = (props: ComponentProps<typeof AutomationFlow>) => {
  const [, setReports] = useState(0);
  return (
    <AutomationFlow
      {...props}
      onValidityChange={(valid) => {
        props.onValidityChange?.(valid);
        setReports((count) => count + 1);
      }}
    />
  );
};

/** Ready to edit: a + on every line, Undo and Redo above. */
export const Hallway: Story = {
  play: async ({ canvas, canvasElement }) => {
    await placed(canvasElement);
    const pluses = await canvas.findAllByRole("button", {
      name: "Add a Step here",
    });
    await expect(pluses.length).toBeGreaterThan(3);
    await expect(canvas.getByRole("button", { name: "Undo" })).toBeDisabled();
  },
};

/** Press + under the Only if, add a Check, then give it Steps for No. */
export const InsertACheck: Story = {
  name: "Insert a check",
  play: async ({ args, canvas, canvasElement }) => {
    const body = within(canvasElement.ownerDocument.body);
    await placed(canvasElement);
    const before = cards(canvasElement);
    const [first] = await canvas.findAllByRole("button", {
      name: "Add a Step here",
    });
    await userEvent.click(first);
    await userEvent.click(await body.findByRole("button", { name: /^Check/u }));
    await waitFor(() => expect(cards(canvasElement)).toBe(before + 2));
    await expect(args.onChange).toHaveBeenCalled();
    await userEvent.click(
      await canvas.findByRole("button", { name: "Add Steps for No" })
    );
    await waitFor(() => expect(cards(canvasElement)).toBe(before + 3));
    await userEvent.click(canvas.getByRole("button", { name: "Undo" }));
    await waitFor(() => expect(cards(canvasElement)).toBe(before + 2));
  },
};

/** Click the Only if: the condition editor opens beside it; removing it drops the check. */
export const EditTheOnlyIf: Story = {
  name: "Edit the Only if",
  play: async ({ canvas, canvasElement }) => {
    await placed(canvasElement);
    const before = cards(canvasElement);
    await userEvent.click(await canvas.findByLabelText(/^Only if:/u));
    await expect(await canvas.findByText("Condition type")).toBeVisible();
    await userEvent.click(
      await canvas.findByRole("button", { name: "Remove Only if" })
    );
    await waitFor(() => expect(cards(canvasElement)).toBe(before - 1));
  },
};

/** A Wait edits its duration on its own card. */
export const EditAWaitOnItsCard: Story = {
  name: "Edit a Wait on its card",
  play: async ({ canvas, canvasElement }) => {
    await placed(canvasElement);
    await userEvent.click(node(canvasElement, "settle"));
    const duration = await within(
      node(canvasElement, "settle")
    ).findByLabelText("Duration");
    await userEvent.clear(duration);
    await userEvent.type(duration, "5{Enter}");
    await expect(
      await canvas.findByRole("article", { name: /^Wait: Wait 5 minutes/u })
    ).toBeVisible();
  },
};

/** Deleting the only Step of a Yes side is refused, with the reason. */
export const RefusedEdit: Story = {
  name: "Refused edit",
  args: { document: porchDocument },
  play: async ({ canvas, canvasElement }) => {
    await placed(canvasElement);
    await userEvent.click(node(canvasElement, "motion-alert"));
    await userEvent.click(
      await canvas.findByRole("button", { name: "Delete" })
    );
    await expect(await canvas.findByRole("alert")).toHaveTextContent(
      "A path needs at least one Step"
    );
  },
};

/** The Continue card on an empty side adds that side's first Step. */
export const FillAnEmptySide: Story = {
  name: "Fill an empty side",
  args: { document: porchDocument },
  play: async ({ canvas, canvasElement }) => {
    const body = within(canvasElement.ownerDocument.body);
    await placed(canvasElement);
    const before = cards(canvasElement);
    await userEvent.click(
      await canvas.findByRole("button", { name: "No: continue. Add Steps" })
    );
    await userEvent.click(
      await body.findByRole("button", { name: /^Message/u })
    );
    await waitFor(() => expect(cards(canvasElement)).toBe(before + 1));
  },
};

/** On a phone the editor opens as a bottom sheet; Move up stands in for dragging. */
export const OnAPhone: Story = {
  name: "On a phone",
  globals: phone,
  play: async ({ canvasElement }) => {
    const body = within(canvasElement.ownerDocument.body);
    await placed(canvasElement);
    await userEvent.click(node(canvasElement, "dim"));
    const sheet = await body.findByRole("dialog");
    const box = sheet.getBoundingClientRect();
    await expect(box.bottom).toBeLessThanOrEqual(window.innerHeight + 1);
    await expect(box.width).toBeLessThanOrEqual(window.innerWidth);
    await userEvent.click(
      within(sheet).getByRole("button", { name: "Move up" })
    );
    await waitFor(() => {
      const settle = node(canvasElement, "settle").getBoundingClientRect();
      const dim = node(canvasElement, "dim").getBoundingClientRect();
      expect(dim.top).toBeLessThan(settle.top);
    });
    await expect(
      canvasElement.querySelector(".react-flow__node.draggable")
    ).toBeNull();
  },
};

/** On a phone the sheet covers the card, so a Wait's duration is in the sheet. */
export const EditAWaitOnAPhone: Story = {
  name: "Edit a Wait on a phone",
  globals: phone,
  play: async ({ args, canvasElement }) => {
    const body = within(canvasElement.ownerDocument.body);
    await placed(canvasElement);
    await userEvent.click(node(canvasElement, "settle"));
    const sheet = await body.findByRole("dialog");
    const duration = within(sheet).getByLabelText("Duration");
    await userEvent.clear(duration);
    await userEvent.type(duration, "5{Enter}");
    await waitFor(() =>
      expect(args.onChange).toHaveBeenLastCalledWith(
        expect.objectContaining({
          source: expect.stringMatching(/"duration_ms":\s*300000\b/u),
        })
      )
    );
  },
};

/** Text a field can't accept holds Save back once, even when the host renders again. */
export const InvalidTextReportedOnce: Story = {
  name: "Invalid text reported once",
  args: { onValidityChange: fn() },
  render: (args) => <RerenderingHost {...args} />,
  play: async ({ args, canvas, canvasElement }) => {
    await placed(canvasElement);
    await userEvent.click(await canvas.findByLabelText(/^Only if:/u));
    const operand = await canvas.findByLabelText(/^Operand/u);
    await userEvent.clear(operand);
    await userEvent.type(operand, "{{");
    await waitFor(() =>
      expect(args.onValidityChange).toHaveBeenLastCalledWith(false)
    );
    await expect(await canvas.findByRole("alert")).toBeVisible();
    await userEvent.type(operand, "{{");
    // Valid when the panel opened, then invalid once: no reset on each render.
    await expect(args.onValidityChange).toHaveBeenCalledTimes(2);
  },
};
