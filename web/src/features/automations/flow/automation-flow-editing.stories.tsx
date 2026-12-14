import type { Meta, StoryObj } from "@storybook/react-vite";
import { useState } from "react";
import type { ComponentProps } from "react";
import {
  expect,
  fireEvent,
  fn,
  userEvent,
  waitFor,
  within,
} from "storybook/test";

import {
  goodnightDocument,
  hallwayDocument,
  porchDocument,
} from "../../../../.storybook/automation-graph-fixtures";
import { entityId } from "../../../../.storybook/fixtures";
import { coreFixture } from "../../../../.storybook/msw-handlers";
import { expectNoHorizontalOverflow } from "../../../../.storybook/play";
import { editAutomationDocument, readAutomationDocument } from "../document";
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
    ...flowMeta.parameters,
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

/** Ready to edit: a + at each insertion point, Undo and Redo above. */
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

/** Tab down a long plan at the width of a 390px phone zoomed to 200%. */
export const KeyboardInsertion: Story = {
  args: { document: goodnightDocument },
  render: (args) => (
    <div className="h-[480px] w-[155px] max-w-full">
      <AutomationFlow {...args} />
    </div>
  ),
  parameters: {
    viewport: {
      options: {
        zoomedPhone: {
          name: "Zoomed phone",
          styles: { width: "195px", height: "422px" },
        },
      },
    },
  },
  globals: { viewport: { value: "zoomedPhone", isRotated: false } },
  play: async ({ canvas, canvasElement }) => {
    await placed(canvasElement);
    const doc = canvasElement.ownerDocument;
    const frame = canvasElement.querySelector(
      '[data-slot="automation-flow-canvas"]'
    );
    if (!frame) {
      throw new Error("Missing Automation canvas");
    }
    const expectInside = (element: Element) => {
      const bounds = frame.getBoundingClientRect();
      const rect = element.getBoundingClientRect();
      expect(rect.left).toBeGreaterThanOrEqual(bounds.left);
      expect(rect.right).toBeLessThanOrEqual(bounds.right);
    };
    await expectNoHorizontalOverflow(canvasElement);
    const json = canvas.getByRole("button", { name: "JSON" });
    await waitFor(() => {
      expectInside(canvas.getByRole("button", { name: "Undo" }));
      expectInside(canvas.getByRole("button", { name: "Redo" }));
      expectInside(json);
    });
    canvas.getByRole("button", { name: "Fit View" }).focus();
    await userEvent.tab();
    await expect(json).toHaveFocus();
    await userEvent.keyboard("{Enter}");
    await expect(json).toHaveAttribute("aria-pressed", "true");
    const source = canvasElement.querySelector('[data-slot="flow-json"]');
    if (!source) {
      throw new Error("Missing JSON view");
    }
    expectInside(source);
    await expectNoHorizontalOverflow(canvasElement);
    await userEvent.keyboard("{Enter}");
    const pluses = await canvas.findAllByRole("button", {
      name: "Add a Step here",
    });
    const [previous, last] = pluses.slice(-2);
    await expect(last.getBoundingClientRect().top).toBeGreaterThan(
      canvas.getByRole("region").getBoundingClientRect().bottom
    );
    previous.focus();
    await userEvent.tab();
    await expect(last).toHaveFocus();
    await waitFor(() => {
      const rect = last.getBoundingClientRect();
      const hit = doc.elementFromPoint(
        rect.left + rect.width / 2,
        rect.top + rect.height / 2
      );
      expect(last.contains(hit)).toBe(true);
    });
    await userEvent.keyboard("{Enter}");
    const picker = await within(doc.body).findByRole("menu");
    await waitFor(() => {
      const rect = picker.getBoundingClientRect();
      expect(rect.left).toBeGreaterThanOrEqual(0);
      expect(rect.right).toBeLessThanOrEqual(window.innerWidth);
      expect(rect.top).toBeGreaterThanOrEqual(0);
      expect(rect.bottom).toBeLessThanOrEqual(window.innerHeight);
    });
    await userEvent.keyboard("{ArrowDown}{ArrowDown}{ArrowDown}{ArrowDown}");
    const choose = within(picker).getByRole("menuitem", { name: /^Choose/u });
    await expect(choose).toHaveFocus();
    await waitFor(() => {
      expect(choose.getBoundingClientRect().bottom).toBeLessThanOrEqual(
        picker.getBoundingClientRect().bottom
      );
    });
    await userEvent.keyboard("{Escape}");
    await waitFor(() => expect(last).toHaveFocus());
    node(canvasElement, "living-off")
      .closest<HTMLElement>('[role="group"]')
      ?.focus();
    await userEvent.tab();
    const kitchen = node(canvasElement, "kitchen-off");
    await waitFor(() => {
      expect(doc.activeElement).toContainElement(kitchen);
      const rect = kitchen.getBoundingClientRect();
      const bounds = frame.getBoundingClientRect();
      expect(rect.left).toBeGreaterThanOrEqual(bounds.left + 2);
      expect(rect.right).toBeLessThanOrEqual(bounds.right - 2);
      expect(rect.top).toBeGreaterThanOrEqual(bounds.top);
      expect(rect.bottom).toBeLessThanOrEqual(
        Math.min(bounds.bottom, window.innerHeight)
      );
      expect(
        kitchen.contains(
          doc.elementFromPoint(
            rect.left + rect.width / 2,
            rect.top + rect.height / 2
          )
        )
      ).toBe(true);
    });
    await expectNoHorizontalOverflow(canvasElement);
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
    first.focus();
    await userEvent.keyboard("{ArrowDown}");
    const check = await body.findByRole("menuitem", { name: /^Check/u });
    await userEvent.keyboard("{End}{ArrowUp}");
    await expect(check).toHaveFocus();
    await userEvent.keyboard("{Enter}");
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
      await canvas.findByRole("article", { name: "Wait: 5 minutes" })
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
      await canvas.findByRole("button", { name: "No: continue. Add Step" })
    );
    await userEvent.click(
      await body.findByRole("menuitem", { name: /^Message/u })
    );
    await waitFor(() => expect(cards(canvasElement)).toBe(before + 1));
  },
};

const center = (element: HTMLElement) => {
  const box = element.getBoundingClientRect();
  return {
    clientX: box.left + box.width / 2,
    clientY: box.top + box.height / 2,
  };
};

const dragBefore = async (root: HTMLElement, from: string, before: string) => {
  const canvas = within(root);
  // A reveal can start panning on the next frame, even after Undo.
  const geometry = async () => {
    const frame = Promise.withResolvers<number>();
    requestAnimationFrame(frame.resolve);
    await frame.promise;
    return [from, before].map((id) =>
      node(root, id).getBoundingClientRect().toJSON()
    );
  };
  await waitFor(async () => {
    const first = await geometry();
    expect(await geometry()).toStrictEqual(first);
    expect(await geometry()).toStrictEqual(first);
  });
  const card = node(root, from);
  const start = center(card);
  const target = node(root, before).getBoundingClientRect();
  // The insertion button immediately above this card becomes a drop zone.
  const [plus] = canvas
    .getAllByRole("button", { name: "Add a Step here" })
    .map(center)
    .filter(
      ({ clientX, clientY }) =>
        clientX > target.left && clientX < target.right && clientY < target.top
    )
    .toSorted((a, b) => b.clientY - a.clientY);
  if (!plus) {
    throw new Error(`No insertion point before ${before}`);
  }

  const mouse = { view: window, buttons: 1 };
  await fireEvent.mouseDown(card, { ...mouse, ...start });
  await fireEvent.mouseMove(card, {
    ...mouse,
    ...start,
    clientX: start.clientX + 12,
  });
  await canvas.findAllByText("Move here");
  await fireEvent.mouseMove(card, { ...mouse, ...plus });
  const drop = await canvas.findByText("Drop here");
  await expect(drop).toBeVisible();
  await fireEvent.mouseUp(drop, { view: window, ...plus });
};

/** Move the Wait into the nested Yes path, undo, then try to empty that path. */
export const DragAcrossBranches: Story = {
  args: { document: porchDocument },
  play: async ({ args, canvas, canvasElement }) => {
    await placed(canvasElement);
    const hold = () => node(canvasElement, "hold").getBoundingClientRect();
    const message = () =>
      node(canvasElement, "motion-alert").getBoundingClientRect();
    await waitFor(() => expect(hold().right).toBeLessThan(message().left));
    const { width } = hold();
    await userEvent.click(canvas.getByRole("button", { name: /zoom out/iu }));
    await waitFor(() => expect(hold().width).toBeLessThan(width));

    await dragBefore(canvasElement, "hold", "motion-alert");
    const definition = structuredClone(porchDocument.definition);
    const [dark] = definition.steps;
    if (dark.kind !== "if" || dark.else?.[0]?.kind !== "if") {
      throw new Error("Expected the nested porch check");
    }
    const [wait] = dark.then.splice(1, 1);
    dark.else[0].then.unshift(wait);
    await waitFor(() =>
      expect(args.onChange).toHaveBeenLastCalledWith(
        expect.objectContaining({ definition })
      )
    );

    const undo = canvas.getByRole("button", { name: "Undo" });
    await userEvent.click(undo);
    await waitFor(() =>
      expect(args.onChange).toHaveBeenLastCalledWith(porchDocument)
    );
    await waitFor(() => expect(hold().right).toBeLessThan(message().left));

    await dragBefore(canvasElement, "motion-alert", "hold");
    await expect(await canvas.findByRole("alert")).toHaveTextContent(
      "A path needs at least one Step"
    );
    await expect(args.onChange).toHaveBeenCalledTimes(2);
    await expect(undo).toBeDisabled();
    await expect(canvas.getByRole("button", { name: "Redo" })).toBeEnabled();
    await expect(hold().right).toBeLessThan(message().left);
  },
};

const settledSheet = async (canvasElement: HTMLElement) => {
  const sheet = await within(canvasElement.ownerDocument.body).findByRole(
    "dialog"
  );
  await expect(sheet).toHaveAttribute("data-presentation", "sheet");
  await waitFor(() => {
    const box = sheet.getBoundingClientRect();
    expect(box.bottom).toBeCloseTo(window.innerHeight, 0);
    expect(box.width).toBeLessThanOrEqual(window.innerWidth);
  });
  return sheet;
};

const swipeDown = async (
  sheet: HTMLElement,
  pointer: (input: Parameters<typeof userEvent.pointer>[0]) => Promise<void>
) => {
  const { top, left, width, height } = sheet.getBoundingClientRect();
  const at = (offset: number) => ({
    target: sheet,
    coords: { clientX: left + width / 2, clientY: top + offset },
  });
  await pointer([
    { ...at(12), keys: "[MouseLeft>]" },
    at(36),
    at(height * 0.85),
  ]);
  await waitFor(() =>
    expect(sheet.getBoundingClientRect().top).toBeGreaterThan(top + 10)
  );
  await pointer({ ...at(height * 0.85), keys: "[/MouseLeft]" });
};

export const SwipeReadOnlySheet: Story = {
  globals: phone,
  args: { mode: "view" },
  play: async ({ canvasElement, userEvent: user }) => {
    await placed(canvasElement);
    await user.click(node(canvasElement, "dim"));
    const sheet = await settledSheet(canvasElement);
    await expectNoHorizontalOverflow(canvasElement);
    await swipeDown(sheet, user.pointer);
    await waitFor(() => expect(sheet).not.toBeInTheDocument());
  },
};

export const SwipePreservesDraft: Story = {
  globals: phone,
  play: async ({ args, canvasElement, userEvent: user }) => {
    await placed(canvasElement);
    await user.click(node(canvasElement, "dim"));
    const sheet = await settledSheet(canvasElement);
    await user.click(within(sheet).getByRole("button", { name: "Advanced" }));
    const parameters = within(sheet).getByLabelText("Parameters");
    await user.clear(parameters);
    await user.type(parameters, "{{{Enter}");
    await expect(parameters).toHaveAttribute("aria-invalid", "true");
    await swipeDown(sheet, user.pointer);
    await expect(await settledSheet(canvasElement)).toBe(sheet);
    await expectNoHorizontalOverflow(canvasElement);
    await expect(parameters).toHaveValue("{");
    await expect(parameters).toHaveAttribute("aria-invalid", "true");
    await expect(args.onChange).not.toHaveBeenCalled();
  },
};

/** On a phone the editor opens as a bottom sheet; Move up stands in for dragging. */
export const OnAPhone: Story = {
  name: "On a phone",
  globals: phone,
  play: async ({ canvasElement }) => {
    await placed(canvasElement);
    await userEvent.click(node(canvasElement, "dim"));
    const sheet = await settledSheet(canvasElement);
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
    const sheet = await settledSheet(canvasElement);
    const unit = within(sheet).getByRole("combobox", { name: "Unit" });
    await userEvent.click(unit);
    await expect(await body.findByRole("listbox")).toBeVisible();
    await userEvent.keyboard("{Escape}");
    await waitFor(() => expect(unit).toHaveFocus());
    await expect(sheet).toBeVisible();
    await expect(unit).toHaveTextContent("minutes");
    await expect(args.onChange).not.toHaveBeenCalled();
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
  args: { document: porchDocument, onValidityChange: fn() },
  render: (args) => <RerenderingHost {...args} />,
  play: async ({ args, canvas, canvasElement }) => {
    await placed(canvasElement);
    await userEvent.click(node(canvasElement, "dark"));
    const operand = await canvas.findByLabelText(/\(lx\)/u);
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

/** The first choice that matches runs, so choices move up and down. */
export const ReorderChoices: Story = {
  name: "Reorder choices",
  args: { document: goodnightDocument },
  play: async ({ args, canvas, canvasElement }) => {
    await placed(canvasElement);
    await userEvent.click(node(canvasElement, "heating"));
    await expect(
      await canvas.findByRole("button", {
        name: /^Move up: Outdoor temperature is below 0\s+°C$/u,
      })
    ).toBeDisabled();
    await userEvent.click(
      canvas.getByRole("button", {
        name: /^Move down: Outdoor temperature is below 0\s+°C$/u,
      })
    );
    await waitFor(() =>
      expect(args.onChange).toHaveBeenLastCalledWith(
        expect.objectContaining({
          source: expect.stringMatching(/"id": "cold"[\s\S]*"id": "freezing"/u),
        })
      )
    );
  },
};

const exactDocument = readAutomationDocument(
  `{"name":"Exact","enabled":false,"triggers":[],"steps":[{"id":"remember","kind":"set_variables","assignments":{"large":9007199254740993}},{"id":"pause","kind":"delay","duration_ms":1000}]}`
);

/** Editing a Step as JSON keeps numbers exactly as written. */
export const ExactJson: Story = {
  name: "Exact JSON",
  args: { document: exactDocument },
  play: async ({ args, canvas, canvasElement }) => {
    await placed(canvasElement);
    await userEvent.click(node(canvasElement, "remember"));
    await userEvent.click(await canvas.findByText("Edit as JSON"));
    const editor = canvas.getByRole<HTMLTextAreaElement>("textbox", {
      name: "Edit as JSON",
    });
    const source = editor.value;
    await expect(source).toContain("9007199254740993");
    await userEvent.clear(editor);
    await userEvent.click(editor);
    await userEvent.paste(source.replace('"remember"', '"keep"'));
    await userEvent.click(canvas.getByRole("button", { name: "Apply" }));
    await waitFor(() =>
      expect(args.onChange).toHaveBeenLastCalledWith(
        expect.objectContaining({
          source: expect.stringContaining('"large": 9007199254740993'),
        })
      )
    );
  },
};

/** Selecting a low card pans until the panel hanging beside it fits too. */
export const PanelFitsOnScreen: Story = {
  name: "Panel fits on screen",
  play: async ({ canvasElement }) => {
    await placed(canvasElement);
    await userEvent.click(node(canvasElement, "tell"));
    const frame = canvasElement.querySelector(".react-flow");
    await waitFor(
      () => {
        const panel = canvasElement.querySelector(".react-flow__node-toolbar");
        expect(panel).not.toBeNull();
        expect(panel?.getBoundingClientRect().bottom).toBeLessThanOrEqual(
          (frame?.getBoundingClientRect().bottom ?? 0) + 1
        );
        // The pan is animated; a busy machine can take longer than the default.
      },
      { timeout: 3000 }
    );
  },
};

/** A refused Parameters edit stays on screen and holds Save back until reset. */
export const RefusedTextHoldsSave: Story = {
  name: "Refused text holds Save",
  args: { onValidityChange: fn() },
  play: async ({ args, canvas, canvasElement }) => {
    await placed(canvasElement);
    await userEvent.click(node(canvasElement, "dim"));
    await userEvent.click(
      await canvas.findByRole("button", { name: "Advanced" })
    );
    const parameters = await canvas.findByLabelText("Parameters");
    await userEvent.clear(parameters);
    await userEvent.type(parameters, "{{{Enter}");
    await expect(parameters).toHaveAttribute("aria-invalid", "true");
    await expect(parameters).toHaveValue("{");
    await waitFor(() =>
      expect(args.onValidityChange).toHaveBeenLastCalledWith(false)
    );
    await userEvent.type(parameters, "{Escape}");
    await waitFor(() =>
      expect(args.onValidityChange).toHaveBeenLastCalledWith(true)
    );
  },
};

/** While a field is held back, Triggers can't be added or removed under it. */
export const NoRemovalWhileInvalid: Story = {
  name: "No removal while a field is invalid",

  play: async ({ args, canvas, canvasElement }) => {
    await placed(canvasElement);
    await userEvent.click(await canvas.findByLabelText(/^When:/u));
    const settings = await canvas.findByRole("button", {
      name: "Automation settings",
    });
    await expect(settings).toHaveAttribute("aria-expanded", "false");
    const operand = await canvas.findByLabelText("Time");
    await userEvent.clear(operand);
    await userEvent.click(settings);
    await expect(
      canvas.getByRole("switch", { name: "Automatic Runs" })
    ).toBeVisible();
    await userEvent.click(settings);
    await expect(operand).toHaveAttribute("aria-invalid", "true");
    await userEvent.click(
      canvas.getByRole("button", { name: "Remove Trigger" })
    );
    await expect(
      await canvas.findByText(/Fix or reset the highlighted field/u)
    ).toBeVisible();
    await expect(args.onChange).not.toHaveBeenCalled();
  },
};

/** On a phone a whole check moves with Move up and Move down. */
export const MoveACheckOnAPhone: Story = {
  name: "Move a check on a phone",
  globals: phone,
  args: { document: goodnightDocument },
  play: async ({ args, canvasElement }) => {
    await placed(canvasElement);
    await userEvent.click(node(canvasElement, "lock-check"));
    const sheet = await settledSheet(canvasElement);
    await userEvent.click(
      within(sheet).getByRole("button", { name: "Move down" })
    );
    await waitFor(() => expect(args.onChange).toHaveBeenCalled());
  },
};

const unknownDestination = readAutomationDocument(
  `{"name":"Lost","enabled":false,"triggers":[],"steps":[{"id":"say","kind":"notification","destination_id":"ndst_01920000-0000-7000-8000-0000000000ff","title":"Hello","message":"Hi"}]}`
);

/** A Message's destination shows even when it is missing from the list. */
export const UnknownDestination: Story = {
  name: "Unknown destination",
  args: { document: unknownDestination },
  play: async ({ canvas, canvasElement }) => {
    await placed(canvasElement);
    await userEvent.click(node(canvasElement, "say"));
    await expect(
      await canvas.findByRole("combobox", { name: "Send to" })
    ).toHaveTextContent("ndst_01920000-0000-7000-8000-0000000000ff");
  },
};

/** Changing what holds a held-back field is refused, so it can't be orphaned. */
export const NoReplacingAroundAnInvalidField: Story = {
  name: "No replacing around an invalid field",
  args: { document: porchDocument, onValidityChange: fn() },
  play: async ({ args, canvas, canvasElement }) => {
    await placed(canvasElement);
    await userEvent.click(node(canvasElement, "dark"));
    const operand = await canvas.findByLabelText(/\(lx\)/u);
    await userEvent.clear(operand);
    await userEvent.type(operand, "{{");
    await userEvent.click(
      await canvas.findByRole("combobox", { name: "Condition type" })
    );
    await userEvent.click(await canvas.findByRole("option", { name: "All" }));
    const refusal = await canvas.findByText(
      /Fix or reset the highlighted field/u
    );
    await expect(refusal).toBeVisible();
    const currentOperand = canvas.getByLabelText(/\(lx\)/u);
    await expect(currentOperand).toHaveValue("{");
    await fireEvent.change(currentOperand, { target: { value: "{x" } });
    await expect(canvas.getByLabelText(/\(lx\)/u)).toHaveValue("{x");
    await expect(refusal).toBeVisible();
    await expect(args.onChange).not.toHaveBeenCalled();
  },
};

/** The Device list names each Entity with its Device, since names repeat. */
export const DeviceNamesInTheList: Story = {
  name: "Device names in the list",
  play: async ({ canvas, canvasElement }) => {
    await placed(canvasElement);
    await userEvent.click(node(canvasElement, "lamp-on"));
    const device = await canvas.findByRole("combobox", { name: "Device" });
    await waitFor(() => expect(device).toHaveTextContent(/^.+ \(.+\)$/u));
  },
};

/** A choice holding invalid text can't move, so the text can't land on another. */
export const NoMovingAChoiceWithAnInvalidField: Story = {
  name: "No moving a choice with an invalid field",
  args: { document: goodnightDocument },
  play: async ({ args, canvas, canvasElement }) => {
    await placed(canvasElement);
    await userEvent.click(node(canvasElement, "heating"));
    const [operand] = await canvas.findAllByLabelText(/\(°C\)/u);
    if (!operand) {
      throw new Error("No Operand field");
    }
    await userEvent.clear(operand);
    await userEvent.type(operand, "{{");
    await userEvent.click(
      canvas.getByRole("button", {
        name: /^Move down: Outdoor temperature is below 0\s+°C$/u,
      })
    );
    await expect(
      await canvas.findByText(/Fix or reset the highlighted field/u)
    ).toBeVisible();
    await expect(args.onChange).not.toHaveBeenCalled();
  },
};

const variablesDocument = readAutomationDocument(
  `{"name":"Late lights","enabled":false,"variables":{"late":true},"triggers":[],"steps":[{"id":"pause","kind":"delay","duration_ms":1000}]}`
);

/** What no form covers, such as starting variables, edits as the whole JSON. */
export const EditStartingVariables: Story = {
  name: "Edit starting variables",
  args: { document: variablesDocument },
  play: async ({ args, canvas, canvasElement }) => {
    await placed(canvasElement);
    await userEvent.click(await canvas.findByLabelText(/^When:/u));
    const disclosure = await canvas.findByRole("button", {
      name: "Edit the whole Automation as JSON",
    });
    await userEvent.click(disclosure);
    const editor = canvas.getByRole<HTMLTextAreaElement>("textbox", {
      name: "Edit the whole Automation as JSON",
    });
    const source = editor.value;
    // Text it refuses first, then a fix: its own refusal must not block the fix.
    await userEvent.clear(editor);
    await userEvent.click(editor);
    await userEvent.paste("{");
    await userEvent.click(canvas.getByRole("button", { name: "Apply" }));
    await expect(await canvas.findByRole("alert")).toBeVisible();
    await userEvent.click(disclosure);
    await expect(disclosure).toHaveAttribute("aria-expanded", "false");
    await userEvent.click(disclosure);
    await expect(editor).toBeVisible();
    await expect(editor).toHaveValue("{");
    await userEvent.clear(editor);
    await userEvent.click(editor);
    await userEvent.paste(source.replace('"late": true', '"late": false'));
    await userEvent.click(canvas.getByRole("button", { name: "Apply" }));
    await waitFor(() =>
      expect(args.onChange).toHaveBeenLastCalledWith(
        expect.objectContaining({
          source: expect.stringContaining('"late": false'),
        })
      )
    );
  },
};

/** Undo starts the open panel over, so text it held back can't keep Save off. */
export const UndoDropsHeldText: Story = {
  name: "Undo drops held text",
  args: { document: goodnightDocument, onValidityChange: fn() },
  play: async ({ args, canvas, canvasElement }) => {
    await placed(canvasElement);
    await userEvent.click(node(canvasElement, "lock-check"));
    const age = await canvas.findByLabelText(/^Maximum State age/u);
    await fireEvent.change(age, { target: { value: "0" } });
    await expect(age).toHaveAttribute("aria-invalid", "true");
    await expect(args.onChange).not.toHaveBeenCalled();
    await userEvent.click(
      await canvas.findByRole("combobox", { name: "State" })
    );
    await userEvent.click(
      await canvas.findByRole("option", { name: /^Unlocked$/iu })
    );
    await waitFor(() =>
      expect(args.onChange).toHaveBeenLastCalledWith(
        expect.objectContaining({
          source: expect.stringContaining('"operand": "unlocked"'),
        })
      )
    );
    await expect(age).toHaveValue("0");
    await expect(args.onValidityChange).toHaveBeenLastCalledWith(false);

    const undo = canvas.getByRole("button", { name: "Undo" });
    await userEvent.click(undo);
    await waitFor(() =>
      expect(args.onChange).toHaveBeenLastCalledWith(goodnightDocument)
    );
    await expect(undo).toBeDisabled();
    const restoredAge = canvas.getByLabelText(/^Maximum State age/u);
    await expect(restoredAge).toHaveValue("30");
    await expect(restoredAge).not.toHaveAttribute("aria-invalid", "true");
    await waitFor(() =>
      expect(args.onValidityChange).toHaveBeenLastCalledWith(true)
    );
    await expect(
      canvas.getByRole("combobox", { name: "State" })
    ).toHaveTextContent(/^Locked$/iu);
  },
};

/** Delete on a focused card removes it; Delete on a toolbar button does not. */
export const DeleteKeyOnlyFromTheCard: Story = {
  name: "Delete key only from the card",
  play: async ({ args, canvas, canvasElement }) => {
    await placed(canvasElement);
    const before = cards(canvasElement);
    await userEvent.click(node(canvasElement, "dim"));
    const json = canvas.getByRole("button", { name: "JSON" });
    json.focus();
    await userEvent.keyboard("{Delete}");
    await expect(args.onChange).not.toHaveBeenCalled();
    await expect(cards(canvasElement)).toBe(before);
    node(canvasElement, "dim")
      .closest<HTMLElement>(".react-flow__node")
      ?.focus();
    await userEvent.keyboard("{Delete}");
    await waitFor(() => expect(cards(canvasElement)).toBe(before - 1));
  },
};

/** Only Entities with Operations are offered as a Command's target. */
export const CommandTargetsTakeOperations: Story = {
  name: "Command targets take Operations",
  play: async ({ canvas, canvasElement }) => {
    await placed(canvasElement);
    await userEvent.click(node(canvasElement, "lamp-on"));
    await userEvent.click(
      await canvas.findByRole("combobox", { name: "Device" })
    );
    const list = within(await canvas.findByRole("listbox"));
    await waitFor(() =>
      expect(list.getAllByRole("option").length).toBeGreaterThan(1)
    );
    await expect(
      list.queryByRole("option", { name: /^Illuminance/u })
    ).toBeNull();
    await expect(
      await list.findByRole("option", { name: /^Kitchen light/u })
    ).toBeVisible();
    await userEvent.keyboard("{Escape}");
  },
};

/** A canvas too narrow for a card and its panel opens the sheet, even on desktop. */
export const NarrowCanvasOpensTheSheet: Story = {
  name: "Narrow canvas opens the sheet",
  decorators: [
    (Story) => (
      <div className="w-[600px]">
        <Story />
      </div>
    ),
  ],
  play: async ({ canvasElement }) => {
    await placed(canvasElement);
    await userEvent.click(node(canvasElement, "dim"));
    const sheet = await settledSheet(canvasElement);
    await expect(
      within(sheet).getByRole("button", { name: "Move up" })
    ).toBeVisible();
    await expect(
      canvasElement.querySelector(".react-flow__node-toolbar")
    ).toBeNull();
  },
};

export const PowerAction: Story = {
  play: async ({ canvas, canvasElement, userEvent: user, args }) => {
    await placed(canvasElement);
    await user.click(node(canvasElement, "lamp-on"));
    const off = await canvas.findByText("Off");
    await expect(
      canvas.getByRole("button", { name: "Advanced" })
    ).toHaveAttribute("aria-expanded", "false");
    await expect(
      canvas.getByRole("button", { name: "Edit as JSON" })
    ).toHaveAttribute("aria-expanded", "false");
    await user.click(off);
    await waitFor(() =>
      expect(args.onChange).toHaveBeenLastCalledWith(
        expect.objectContaining({
          source: expect.stringContaining('"value": false'),
        })
      )
    );
    await user.click(canvas.getByRole("button", { name: "Undo" }));
    await waitFor(() =>
      expect(args.onChange).toHaveBeenLastCalledWith(hallwayDocument)
    );
  },
};

export const TemperatureTargets: Story = {
  args: { document: goodnightDocument },
  play: async ({ canvas, canvasElement, userEvent: user, args }) => {
    await placed(canvasElement);
    await user.click(node(canvasElement, "heat-high"));
    const heating = await canvas.findByLabelText("Heating (°C)");
    await expect(heating).toHaveValue("19");
    await user.clear(heating);
    await user.type(heating, "19.5{Enter}");
    await waitFor(() =>
      expect(args.onChange).toHaveBeenLastCalledWith(
        expect.objectContaining({
          source: expect.stringContaining('"low": 19500'),
        })
      )
    );
    await expect(canvas.getByLabelText("Cooling (°C)")).toHaveValue("24");
  },
};

const targets = coreFixture({
  entities: (entity) => [
    {
      ...entity(501),
      support: {
        state: {
          modes: ["heat_cool"],
          fan_modes: [],
          temperature_minimum: 10_000,
          temperature_maximum: 30_000,
          humidity_minimum: 30,
          humidity_maximum: 65,
        },
        operations: { set_range: {}, set_humidity: {}, set_target: {} },
      },
      quantities: Object.fromEntries(
        [
          "/target_temperature_low",
          "/target_temperature_high",
          "/target_temperature",
        ].map((key) => [key, { unit: "Cel", label: "°C", fraction_digits: 1 }])
      ),
    },
  ],
});
const climate =
  readAutomationDocument(`{"name":"Evening climate","enabled":true,"triggers":[],"steps":[
{"id":"heat","kind":"command","entity_id":"${entityId(501)}","operation":"set_range","parameters":{"low":19000,"high":24000}},
{"id":"humidity","kind":"command","entity_id":"${entityId(501)}","operation":"set_humidity","parameters":{"humidity":45.5}}]}`);

export const InvalidTargets: Story = {
  parameters: targets,
  args: { document: climate, onValidityChange: fn() },
  play: async ({ args, canvas, canvasElement, userEvent: user }) => {
    await placed(canvasElement);
    await user.click(node(canvasElement, "heat"));
    const low = await canvas.findByLabelText("Heating (°C)");
    const refuse = async (value: string) => {
      await user.clear(low);
      await user.type(low, `${value}{Enter}`);
      await expect(low).toHaveAttribute("aria-invalid", "true");
      await expect(args.onValidityChange).toHaveBeenLastCalledWith(false);
      await expect(args.onChange).not.toHaveBeenCalled();
    };
    await refuse("9");
    await refuse("25");
    await user.clear(low);
    await user.type(low, "24{Enter}");
    await waitFor(() =>
      expect(args.onValidityChange).toHaveBeenLastCalledWith(true)
    );
    await expect(args.onChange).toHaveBeenCalledTimes(1);
    await user.click(canvas.getByRole("button", { name: "Undo" }));
    await waitFor(() =>
      expect(args.onChange).toHaveBeenLastCalledWith(climate)
    );
    await expect(canvas.getByLabelText("Heating (°C)")).toHaveValue("19");
  },
};

export const FractionalHumidity: Story = {
  parameters: targets,
  args: { document: climate, onValidityChange: fn() },
  play: async ({ args, canvas, canvasElement, userEvent: user }) => {
    await placed(canvasElement);
    await user.click(node(canvasElement, "humidity"));
    const field = await canvas.findByLabelText("Humidity (%)");
    await expect(field).toHaveValue("45.5");
    await user.clear(field);
    await user.type(field, "65.1{Enter}");
    await expect(field).toHaveAttribute("aria-invalid", "true");
    await expect(args.onChange).not.toHaveBeenCalled();
    await user.clear(field);
    await user.type(field, "40.25{Enter}");
    await waitFor(() =>
      expect(args.onChange).toHaveBeenLastCalledWith(
        expect.objectContaining({
          source: expect.stringContaining('"humidity":40.25'),
        })
      )
    );
    await expect(args.onValidityChange).toHaveBeenLastCalledWith(true);
    await user.click(canvas.getByRole("button", { name: "Undo" }));
    await waitFor(() =>
      expect(args.onChange).toHaveBeenLastCalledWith(climate)
    );
  },
};

export const ChangeToBrightness: Story = {
  args: { onValidityChange: fn() },
  play: async ({ args, canvas, canvasElement, userEvent: user }) => {
    await placed(canvasElement);
    await user.click(node(canvasElement, "lamp-on"));
    await user.click(await canvas.findByRole("combobox", { name: "Device" }));
    await user.click(
      await canvas.findByRole("option", { name: /^Lamp brightness/u })
    );
    await expect(await canvas.findByRole("alert")).toHaveTextContent(
      "Update the parameters"
    );
    await expect(args.onChange).not.toHaveBeenCalled();
    await expect(args.onValidityChange).toHaveBeenLastCalledWith(false);
    const parameters = canvas.getByLabelText("Parameters");
    await user.clear(parameters);
    await user.paste('{"value":55}');
    await user.keyboard("{Enter}");
    await waitFor(() =>
      expect(args.onValidityChange).toHaveBeenLastCalledWith(true)
    );
    await expect(args.onChange).toHaveBeenCalledTimes(1);
    await expect(canvas.getByLabelText("Brightness (%)")).toHaveValue(55);
    const undo = canvas.getByRole("button", { name: "Undo" });
    await expect(undo).toBeEnabled();
    undo.focus();
    await user.keyboard(" ");
    await waitFor(() => expect(undo).toBeDisabled());
    await waitFor(() =>
      expect(args.onChange).toHaveBeenLastCalledWith(hallwayDocument)
    );
  },
};

export const MultilineMessage: Story = {
  args: {
    document: readAutomationDocument(
      hallwayDocument.source.replace(
        "The hallway light is on for the evening.",
        "Hallway\\nLight on"
      )
    ),
  },
  play: async ({ args, canvasElement, userEvent: user }) => {
    await placed(canvasElement);
    const card = node(canvasElement, "tell");
    await user.click(card);
    const message = await within(card).findByRole("textbox", {
      name: "Message",
    });
    await expect(message).toHaveValue("Hallway\nLight on");
    await user.click(message);
    await user.keyboard("{End}{Enter}After dusk");
    await user.tab();
    await waitFor(() =>
      expect(args.onChange).toHaveBeenLastCalledWith(
        expect.objectContaining({
          source: expect.stringContaining("Hallway\\nLight on\\nAfter dusk"),
        })
      )
    );
  },
};

export const ConditionSource: Story = {
  args: { onValidityChange: fn() },
  play: async ({ args, canvas, canvasElement, userEvent: user }) => {
    await placed(canvasElement);
    await user.click(node(canvasElement, "#admission"));
    const label = "Edit condition as JSON";
    const expand = await canvas.findByRole("button", { name: label });
    await expect(expand).toHaveAttribute("aria-expanded", "false");
    await user.click(expand);
    const field = canvas.getByRole<HTMLTextAreaElement>("textbox", {
      name: label,
    });
    const saved = field.value;
    await user.clear(field);
    await user.paste(saved.replace("false", "true"));
    await expect(args.onValidityChange).toHaveBeenLastCalledWith(false);
    await user.keyboard("{Escape}");
    await expect(field).toBeVisible();
    await user.click(node(canvasElement, "lamp-on"));
    await expect(field).toHaveValue(saved.replace("false", "true"));
    await user.click(canvas.getByRole("button", { name: "Reset" }));
    await expect(field).toHaveValue(saved);
    await expect(args.onValidityChange).toHaveBeenLastCalledWith(true);
    await expect(args.onChange).not.toHaveBeenCalled();
    await user.clear(field);
    await user.paste(saved.replace("false", "true"));
    await user.click(canvas.getByRole("button", { name: "Apply" }));
    await waitFor(() => expect(args.onChange).toHaveBeenCalledTimes(1));
    await expect(args.onValidityChange).toHaveBeenLastCalledWith(true);
    await user.click(canvas.getByRole("button", { name: "Undo" }));
    await waitFor(() =>
      expect(args.onChange).toHaveBeenLastCalledWith(hallwayDocument)
    );
    await user.click(await canvas.findByRole("button", { name: label }));
    const reopened = canvas.getByRole("textbox", { name: label });
    await expect(reopened).toHaveValue(saved);
    await user.click(reopened);
    await user.keyboard("{Escape}");
    await waitFor(() => expect(reopened).not.toBeInTheDocument());
  },
};

export const ChangeOperation: Story = {
  parameters: targets,
  args: { document: climate, onValidityChange: fn() },
  play: async ({ args, canvas, canvasElement, userEvent: user }) => {
    await placed(canvasElement);
    await user.click(node(canvasElement, "heat"));
    await user.click(
      await canvas.findByRole("combobox", { name: "Operation" })
    );
    await user.click(await canvas.findByRole("option", { name: "set target" }));
    await expect(await canvas.findByRole("alert")).toHaveTextContent(
      "Update the parameters"
    );
    await expect(args.onValidityChange).toHaveBeenLastCalledWith(false);
    const parameters = canvas.getByLabelText("Parameters");
    await user.clear(parameters);
    await user.paste('{"temperature":31000}');
    await user.keyboard("{Enter}");
    await expect(parameters).toHaveAttribute("aria-invalid", "true");
    await expect(args.onChange).not.toHaveBeenCalled();
    await user.clear(parameters);
    await user.paste('{"temperature":20500}');
    await user.keyboard("{Enter}");
    await expect(await canvas.findByLabelText("Target (°C)")).toHaveValue(
      "20.5"
    );
    await expect(args.onValidityChange).toHaveBeenLastCalledWith(true);
    await expect(args.onChange).toHaveBeenCalledTimes(1);
    const undo = canvas.getByRole("button", { name: "Undo" });
    undo.focus();
    await user.keyboard(" ");
    await waitFor(() =>
      expect(args.onChange).toHaveBeenLastCalledWith(climate)
    );
  },
};

export const CheckSource: Story = {
  args: { document: goodnightDocument },
  play: async ({ canvas, canvasElement, userEvent: user, args }) => {
    await placed(canvasElement);
    await user.click(node(canvasElement, "garage-open"));
    const label = "Edit condition as JSON";
    await user.click(await canvas.findByRole("button", { name: label }));
    const source = canvas.getByRole<HTMLTextAreaElement>("textbox", {
      name: label,
    });
    await expect(source.value).toContain('"value_pointer": "/position"');
    await expect(source.value).not.toContain('"then"');
    const changed = source.value.replace('"operand": 0', '"operand": 25');
    await user.clear(source);
    await user.paste(changed);
    await user.click(canvas.getByRole("button", { name: "Apply" }));
    await waitFor(() =>
      expect(args.onChange).toHaveBeenLastCalledWith(
        expect.objectContaining({
          source: expect.stringContaining('"operand": 25'),
        })
      )
    );
    await expect(node(canvasElement, "close-garage")).toBeInTheDocument();
  },
};

const customReading = editAutomationDocument(
  editAutomationDocument(
    goodnightDocument,
    [
      "steps",
      goodnightDocument.definition.steps.findIndex(
        (item) => item.id === "heating"
      ),
      "branches",
      1,
      "conditions",
      "value_pointer",
    ],
    '"/custom_limit"'
  ),
  [
    "steps",
    goodnightDocument.definition.steps.findIndex(
      (item) => item.id === "heating"
    ),
    "branches",
    1,
    "conditions",
    "operand",
  ],
  "9007199254740993"
);

export const ChoiceSource: Story = {
  args: { document: customReading },
  play: async ({ canvas, canvasElement, userEvent: user, args }) => {
    await placed(canvasElement);
    await user.click(node(canvasElement, "heating"));
    const buttons = await canvas.findAllByRole("button", {
      name: /^Edit condition as JSON:/u,
    });
    await expect(buttons).toHaveLength(2);
    await expect(buttons[1]).toHaveAttribute("aria-expanded", "false");
    await user.click(buttons[1]);
    const source = canvas
      .getAllByRole<HTMLTextAreaElement>("textbox", {
        name: /^Edit condition as JSON:/u,
      })
      .find((item) => item.value.includes('"below-eight"'));
    if (!source) {
      throw new Error("Missing second choice source");
    }
    await expect(source.value).toContain("9007199254740993");
    await expect(source.value).toContain('"/custom_limit"');
    const changed = source.value.replace('"lt"', '"lte"');
    await user.clear(source);
    await user.paste(changed);
    const group = source.closest("section");
    if (!group) {
      throw new Error("Missing branch");
    }
    await user.click(within(group).getByRole("button", { name: "Apply" }));
    await waitFor(() =>
      expect(args.onChange).toHaveBeenLastCalledWith(
        expect.objectContaining({
          source: expect.stringContaining(changed),
        })
      )
    );
    await user.click(canvas.getByRole("button", { name: "Undo" }));
    await waitFor(() =>
      expect(args.onChange).toHaveBeenLastCalledWith(customReading)
    );
  },
};

export const DisjointChoices: Story = {
  parameters: coreFixture({ entities: (entity) => [entity(304), entity(305)] }),
  args: {
    document: readAutomationDocument(
      `{"name":"Air","enabled":true,"triggers":[],"steps":[{"id":"mode","kind":"command","entity_id":"${entityId(304)}","operation":"set","parameters":{"value":"manual"}}]}`
    ),
    onValidityChange: fn(),
  },
  play: async ({ args, canvas, canvasElement, userEvent: user }) => {
    await placed(canvasElement);
    await user.click(node(canvasElement, "mode"));
    await user.click(await canvas.findByRole("combobox", { name: "Device" }));
    await user.click(
      await canvas.findByRole("option", { name: /^Fan level/u })
    );
    await expect(await canvas.findByRole("alert")).toHaveTextContent(
      "1, 2, 3, 4"
    );
    await expect(args.onValidityChange).toHaveBeenLastCalledWith(false);
    const field = canvas.getByLabelText("Parameters");
    await expect(field).toHaveValue('{"value":"manual"}');
    await user.clear(field);
    await user.paste('{"value":"sleep"}');
    await user.keyboard("{Enter}");
    await expect(field).toHaveAttribute("aria-invalid", "true");
    await expect(args.onChange).not.toHaveBeenCalled();
    await user.clear(field);
    await user.paste('{"value":"3"}');
    await user.keyboard("{Enter}");
    await waitFor(() =>
      expect(args.onValidityChange).toHaveBeenLastCalledWith(true)
    );
    await expect(args.onChange).toHaveBeenCalledTimes(1);
    await expect(args.onChange).toHaveBeenCalledWith(
      expect.objectContaining({
        definition: expect.objectContaining({
          steps: [
            expect.objectContaining({
              entity_id: entityId(305),
              parameters: { value: "3" },
            }),
          ],
        }),
      })
    );
  },
};

export const IndependentChoiceDrafts: Story = {
  args: { document: goodnightDocument, onValidityChange: fn() },
  play: async ({ args, canvas, canvasElement, userEvent: user }) => {
    await placed(canvasElement);
    await user.click(node(canvasElement, "heating"));
    const name = /^Edit condition as JSON:/u;
    const buttons = await canvas.findAllByRole("button", { name });
    await user.click(buttons[0]);
    await user.click(buttons[1]);
    const [first, second] = canvas.getAllByRole<HTMLTextAreaElement>(
      "textbox",
      { name }
    );
    const draft = async (field: HTMLTextAreaElement) => {
      const changed = field.value.replace('"lt"', '"lte"');
      await user.clear(field);
      await user.paste(changed);
      return changed;
    };
    const a = await draft(first);
    const b = await draft(second);
    await user.click(canvas.getAllByRole("button", { name: "Apply" })[0]);
    await waitFor(() =>
      expect(args.onChange).toHaveBeenCalledWith(
        expect.objectContaining({ source: expect.stringContaining(a) })
      )
    );
    await expect(args.onValidityChange).toHaveBeenLastCalledWith(false);
    await expect(second).toHaveValue(b);
    const branch = second.closest("section");
    if (!branch) {
      throw new Error("Missing second choice");
    }
    await user.click(within(branch).getByRole("button", { name: "Apply" }));
    await waitFor(() =>
      expect(args.onValidityChange).toHaveBeenLastCalledWith(true)
    );
    await expect(args.onChange).toHaveBeenLastCalledWith(
      expect.objectContaining({ source: expect.stringContaining(a) })
    );
    await expect(args.onChange).toHaveBeenLastCalledWith(
      expect.objectContaining({ source: expect.stringContaining(b) })
    );
  },
};
