import type { Meta, StoryObj } from "@storybook/react-vite";
import MockDate from "mockdate";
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
} from "../../../../.storybook/automation-graph-fixtures";
import { hallwayRunning } from "../../../../.storybook/automation-run-fixtures";
import { fixtureNow } from "../../../../.storybook/fixtures";
import { expectNoHorizontalOverflow } from "../../../../.storybook/play";
import { Button } from "../../../components/button";
import { AutomationFlow } from "./automation-flow";
import {
  clickChoice,
  flowMeta,
  node,
  phone,
  placed,
} from "./flow-story-helpers";

const meta = {
  title: "Components/Automations/Flow/Panels",
  component: AutomationFlow,
  tags: ["ai-generated"],
  decorators: flowMeta.decorators,
  beforeEach: flowMeta.beforeEach,
  parameters: flowMeta.parameters,
  args: {
    document: hallwayDocument,
    variant: "panel",
    mode: "edit",
    onChange: fn(),
    headingLevel: 2,
  },
} satisfies Meta<typeof AutomationFlow>;
export default meta;
type Story = StoryObj<typeof meta>;

const focusCard = async (canvasElement: HTMLElement) => {
  await placed(canvasElement);
  const card = node(canvasElement, "lamp-on").closest<HTMLElement>(
    ".react-flow__node"
  );
  if (!card) {
    throw new Error("Missing Action card");
  }
  await waitFor(() => expect(card).toBeVisible());
  card.focus();
  await expect(card).toHaveFocus();
  return card;
};

export const KeyboardReturn: Story = {
  play: async ({ canvas, canvasElement }) => {
    const card = await focusCard(canvasElement);
    await userEvent.keyboard("{Enter}");
    const close = await canvas.findByRole("button", { name: "Close" });
    await waitFor(() => expect(close).toHaveFocus());
    await userEvent.click(canvas.getByRole("combobox", { name: "Device" }));
    await canvas.findByRole("listbox");
    await userEvent.keyboard("{Escape}");
    await expect(close).toBeVisible();
    await userEvent.keyboard("{Escape}");
    await expect(card).toHaveFocus();
    await expect(close).not.toBeInTheDocument();
  },
};

export const PhoneSheet: Story = {
  globals: phone,
  play: async ({ canvasElement }) => {
    const card = await focusCard(canvasElement);
    await userEvent.keyboard(" ");
    const sheet = await within(canvasElement.ownerDocument.body).findByRole(
      "dialog"
    );
    const close = within(sheet).getByRole("button", { name: "Close" });
    await expect(close.getBoundingClientRect().height).toBeGreaterThanOrEqual(
      44
    );
    await expect(sheet).toHaveAttribute("data-presentation", "sheet");
    await waitFor(() => {
      expect(sheet.getBoundingClientRect().bottom).toBeCloseTo(
        window.innerHeight,
        0
      );
      expect(sheet.contains(sheet.ownerDocument.activeElement)).toBe(true);
    });
    await userEvent.keyboard("{Escape}");
    await waitFor(() => expect(card).toHaveFocus());
  },
};

export const ShortCanvas: Story = {
  decorators: [
    (Story) => (
      <div className="h-[440px]">
        <Story />
      </div>
    ),
  ],
  play: async ({ canvas, canvasElement }) => {
    const card = await focusCard(canvasElement);
    await userEvent.click(card);
    const close = await canvas.findByRole("button", { name: "Close" });
    const panel = close.closest("section");
    const map = canvasElement.querySelector(".react-flow__minimap");
    if (!panel || !map) {
      throw new Error("Missing desktop panel or overview");
    }
    const frame = canvas.getAllByRole("region")[0].getBoundingClientRect();
    const fits = () => {
      const box = panel.getBoundingClientRect();
      expect(box.width).toBeCloseTo(380, 2);
      expect(box.left - card.getBoundingClientRect().right).toBeCloseTo(20, 0);
      expect(box.top).toBeGreaterThanOrEqual(frame.top);
      expect(box.right).toBeLessThanOrEqual(frame.right);
      expect(box.bottom).toBeLessThan(map.getBoundingClientRect().top);
    };
    await waitFor(fits);
    const { width } = card.getBoundingClientRect();
    await userEvent.click(canvas.getByRole("button", { name: /zoom out/iu }));
    await waitFor(() => {
      expect(card.getBoundingClientRect().width).toBeLessThan(width);
      fits();
    });
    const { left } = card.getBoundingClientRect();
    await fireEvent.wheel(card, { deltaX: 60 });
    await waitFor(() => {
      expect(card.getBoundingClientRect().left).toBeLessThan(left);
      fits();
    });
    await userEvent.click(canvas.getByText("Edit as JSON"));
    const source = await canvas.findByRole("textbox", { name: "Edit as JSON" });
    source.focus();
    await waitFor(() => {
      fits();
      expect(panel.scrollHeight).toBeGreaterThan(panel.clientHeight);
      expect(close.getBoundingClientRect().top).toBeGreaterThanOrEqual(
        panel.getBoundingClientRect().top
      );
    });
    await userEvent.click(canvas.getByRole("button", { name: "JSON" }));
    const json = canvasElement.querySelector('[data-slot="flow-json"]');
    await expect(json).toBeVisible();
    await expect(json?.getBoundingClientRect().bottom).toBeLessThanOrEqual(
      frame.bottom
    );
  },
};

const expectHit = (button: HTMLElement) => {
  const { left, top, width, height } = button.getBoundingClientRect();
  const hit = button.ownerDocument.elementFromPoint(
    left + width / 2,
    top + height / 2
  );
  expect(button.contains(hit)).toBe(true);
};

const NarrowWorkspace = (props: ComponentProps<typeof AutomationFlow>) => {
  const [editing, setEditing] = useState(false);
  const [actions, setActions] = useState<HTMLDivElement | null>(null);
  return (
    <div className="flex h-full w-[240px] max-w-full flex-col">
      <div className="flex items-center">
        <Button size="touch" onClick={() => setEditing(!editing)}>
          {editing ? "Done editing" : "Edit"}
        </Button>
        <div ref={setActions} />
      </div>
      <AutomationFlow
        {...props}
        settingsHost={actions}
        mode={editing ? "edit" : "view"}
      />
    </div>
  );
};

/** Workspace editing keeps the mounted canvas and its current pan. */
export const NarrowEditTransition: Story = {
  render: (args) => <NarrowWorkspace {...args} />,
  play: async ({ canvas, canvasElement }) => {
    await placed(canvasElement);
    const when = await canvas.findByRole("article", { name: /^When:/u });
    await waitFor(() => expectHit(when));
    const initial = when.getBoundingClientRect();
    await fireEvent.wheel(when, { deltaX: -24 });
    await waitFor(() =>
      expect(when.getBoundingClientRect().left).toBeGreaterThan(initial.left)
    );
    const panned = when.getBoundingClientRect();
    await userEvent.click(canvas.getByRole("button", { name: "Edit" }));
    const add = await canvas.findByRole("button", { name: "Add Trigger" });
    await waitFor(() => {
      const card = when.getBoundingClientRect();
      expect(card.top).toBeGreaterThan(add.getBoundingClientRect().bottom);
      expect(card.left).toBeCloseTo(panned.left, 0);
      expect(card.width).toBeCloseTo(panned.width, 0);
      expectHit(when);
      expectHit(add);
    });
  },
};

export const PanLimits: Story = {
  decorators: ShortCanvas.decorators,
  play: async ({ canvas, canvasElement }) => {
    const card = await focusCard(canvasElement);
    await userEvent.click(card);
    const close = await canvas.findByRole("button", { name: "Close" });
    const panel = close.closest("section");
    const frame = card.closest(".react-flow");
    if (!panel || !frame) {
      throw new Error("Missing panel or canvas");
    }
    const bounds = frame.getBoundingClientRect();
    const zoom = canvas.getByRole("button", { name: /zoom in/iu });
    const json = canvas.getByRole("button", { name: "JSON" });
    const add = canvas.getByRole("button", { name: "Add Trigger" });
    const initial = add.getBoundingClientRect();
    const fits = () => {
      const box = panel.getBoundingClientRect();
      expect(box.left - card.getBoundingClientRect().right).toBeCloseTo(20, 0);
      const button = add.getBoundingClientRect();
      expect(button.left).toBeCloseTo(initial.left, 0);
      expect(button.top).toBeCloseTo(initial.top, 0);
      expect(box.left).toBeGreaterThan(button.right);
      expectHit(add);
      expect(box.right).toBeLessThanOrEqual(bounds.right);
      expectHit(close);
      expectHit(json);
      expectHit(zoom);
    };
    await waitFor(fits);
    await userEvent.click(canvas.getByText("Edit as JSON"));
    const source = await canvas.findByRole("textbox", { name: "Edit as JSON" });
    source.focus();
    await userEvent.keyboard("{End} {Tab}");
    const apply = canvas.getByRole("button", { name: "Apply" });
    await expect(apply).toHaveFocus();
    const { left } = panel.getBoundingClientRect();
    await fireEvent.wheel(card, { deltaX: 1400 });
    await waitFor(() => {
      expect(panel.getBoundingClientRect().left).toBeLessThan(left);
      fits();
      expectHit(apply);
    });
    const { width } = card.getBoundingClientRect();
    await userEvent.click(zoom);
    await waitFor(() => {
      expect(card.getBoundingClientRect().width).toBeGreaterThan(width);
      fits();
    });
    await fireEvent.wheel(card, { deltaX: -1400 });
    await waitFor(() => {
      expect(panel.getBoundingClientRect().right).toBeGreaterThan(
        bounds.right - 24
      );
      fits();
    });
  },
};

export const HeldReading: Story = {
  decorators: [
    (Story) => (
      <div data-slot="test-host" className="h-full">
        <Story />
      </div>
    ),
  ],
  args: { onValidityChange: fn() },
  play: async ({ args, canvas, canvasElement }) => {
    await placed(canvasElement);
    await userEvent.click(
      await canvas.findByRole("button", { name: "Add Trigger" })
    );
    await clickChoice(canvasElement, "Trigger type", "Sequence");
    await expect(
      canvas.getAllByRole("group", { name: /^Stage \d+$/u })
    ).toHaveLength(1);
    await expect(canvas.queryByLabelText("Limit time to finish")).toBeNull();
    const choose = async (name: string, option: string) => {
      canvas
        .getByRole("combobox", { name })
        .scrollIntoView({ block: "center" });
      await clickChoice(canvasElement, name, option);
    };
    await choose("Device", "Garage door opener");
    await choose("Entity", "Garage door");
    await choose("Reading", "Position");
    await choose("Comparison", "Above");
    await userEvent.type(canvas.getByLabelText("Value · %"), "1");
    await userEvent.type(canvas.getByLabelText("Duration"), "61");
    const panel = await canvas.findByRole("region", { name: "Add Trigger" });
    const confirm = within(panel).getByRole("button", { name: "Add Trigger" });
    confirm.scrollIntoView({ block: "nearest" });
    await waitFor(() => expectHit(confirm));
    await userEvent.click(confirm);
    await canvas.findByRole("button", { name: "Remove Trigger" });
    await expect(canvas.getByLabelText("Duration")).toHaveValue("61");
    const position = await canvas.findByLabelText("Value · %");
    await fireEvent.change(position, { target: { value: "34" } });
    await userEvent.clear(position);
    await userEvent.type(position, "101");
    await expect(position).toHaveAttribute("aria-invalid", "true");
    await userEvent.click(canvas.getByRole("article", { name: /^Only if:/u }));
    await userEvent.click(canvas.getByRole("button", { name: "Close" }));
    await userEvent.keyboard("{Escape}");
    const host = position.closest<HTMLElement>('[data-slot="test-host"]');
    if (!host) {
      throw new Error("Missing resizable host");
    }
    host.style.width = "350px";
    const undo = canvas.getByRole("button", { name: "Undo last edit" });
    await waitFor(() => {
      expect(undo.getBoundingClientRect().right).toBeLessThanOrEqual(
        host.getBoundingClientRect().right
      );
      expectHit(undo);
      expectHit(canvas.getByRole("button", { name: "Close" }));
    });
    await expectNoHorizontalOverflow(canvasElement);
    await expect(host.scrollWidth).toBeLessThanOrEqual(host.clientWidth);
    await expect(position).toHaveValue("101");
    await expect(args.onValidityChange).toHaveBeenLastCalledWith(false);
    await userEvent.click(
      canvas.getByRole("button", { name: "Undo last edit" })
    );
    await waitFor(() =>
      expect(args.onValidityChange).toHaveBeenLastCalledWith(true)
    );
    host.style.width = "";
    await expect(canvas.getByLabelText("Value · %")).toHaveValue("1");
    await userEvent.click(canvas.getByRole("article", { name: /^Only if:/u }));
    await expect(canvas.queryByLabelText("Value · %")).toBeNull();
  },
};

export const HeldSheet: Story = {
  globals: phone,
  args: { onValidityChange: fn() },
  play: async ({ args, canvasElement }) => {
    const card = await focusCard(canvasElement);
    await userEvent.keyboard("{Enter}");
    const body = within(canvasElement.ownerDocument.body);
    const panel = within(await body.findByRole("dialog"));
    await userEvent.click(panel.getByText("Edit as JSON"));
    const editor = await panel.findByRole("textbox", { name: "Edit as JSON" });
    await userEvent.clear(editor);
    await userEvent.type(editor, "unfinished");
    await userEvent.tab();
    await userEvent.keyboard("{Escape}");
    await expect(editor).toHaveValue("unfinished");
    await userEvent.click(panel.getByRole("button", { name: "Close" }));
    await expect(editor).toHaveValue("unfinished");
    await expect(args.onValidityChange).toHaveBeenLastCalledWith(false);
    await userEvent.click(panel.getByRole("button", { name: "Reset" }));
    await userEvent.keyboard("{Escape}");
    await waitFor(() => expect(card).toHaveFocus());
  },
};

const RefreshingRun = () => {
  const [entry, setEntry] = useState(hallwayRunning);
  return (
    <AutomationFlow
      document={hallwayDocument}
      variant="panel"
      historyEntry={entry}
      runControls={
        <Button onClick={() => setEntry({ ...hallwayRunning })}>
          Refresh Run
        </Button>
      }
    />
  );
};

export const FreshEvidence: Story = {
  render: () => <RefreshingRun />,
  play: async ({ canvas, canvasElement }) => {
    await placed(canvasElement);
    await canvas.findByText(/^Waiting until /u);
    try {
      MockDate.set(Date.parse(fixtureNow) + 5000);
      await userEvent.click(node(canvasElement, "settle"));
      await expect(await canvas.findByText("4 min 26 s elapsed")).toBeVisible();
      const started = canvasElement.querySelector("time")?.dateTime;
      await userEvent.click(
        canvas.getByRole("button", { name: "Refresh Run" })
      );
      await expect(await canvas.findByText("4 min 31 s elapsed")).toBeVisible();
      await expect(canvasElement.querySelector("time")?.dateTime).toBe(started);
    } finally {
      MockDate.set(fixtureNow);
    }
  },
};

export const InlineDraft: Story = {
  args: { onValidityChange: fn() },
  play: async ({ args, canvas, canvasElement }) => {
    await placed(canvasElement);
    const card = node(canvasElement, "settle");
    await userEvent.click(card);
    await userEvent.click(await canvas.findByText("Edit as JSON"));
    const source = await canvas.findByRole("textbox", { name: "Edit as JSON" });
    await userEvent.clear(source);
    await userEvent.type(source, "unfinished");
    const inline = within(card);
    const duration = inline.getByLabelText("Duration");
    await userEvent.clear(duration);
    await userEvent.type(duration, "5{Enter}");
    await expect(args.onChange).not.toHaveBeenCalled();
    await expect(source).toHaveValue("unfinished");
    await expect(args.onValidityChange).toHaveBeenLastCalledWith(false);
    await expect(canvas.getByText(/Correct, apply or reset/u)).toBeVisible();
    await userEvent.click(canvas.getByRole("button", { name: "Reset" }));
    await userEvent.clear(duration);
    await userEvent.type(duration, "5{Enter}");
    await waitFor(() => expect(args.onChange).toHaveBeenCalledTimes(1));
  },
};

export const ResizeHeldSheet: Story = {
  decorators: [
    (Story) => (
      <div data-slot="test-host" className="h-full w-[360px]">
        <Story />
      </div>
    ),
  ],
  args: { onValidityChange: fn() },
  play: async ({ args, canvasElement }) => {
    const card = await focusCard(canvasElement);
    await userEvent.keyboard("{Enter}");
    const host = card.closest<HTMLElement>('[data-slot="test-host"]');
    const frame = card.closest(".react-flow");
    if (!host || !frame) {
      throw new Error("Missing flow host");
    }
    const body = within(canvasElement.ownerDocument.body);
    const sheet = await body.findByRole("dialog");
    const panel = within(sheet);
    await userEvent.click(panel.getByText("Edit as JSON"));
    const source = await panel.findByRole("textbox", { name: "Edit as JSON" });
    await userEvent.clear(source);
    await userEvent.type(source, "unfinished");
    host.style.width = "840px";
    await waitFor(() => expect(frame.clientWidth).toBeGreaterThan(760));
    await expect(body.getByRole("dialog")).toBe(sheet);
    await expect(source).toHaveValue("unfinished");
    await expect(args.onValidityChange).toHaveBeenLastCalledWith(false);
    await userEvent.click(panel.getByRole("button", { name: "Reset" }));
    await userEvent.click(panel.getByRole("button", { name: "Close" }));
    await userEvent.click(card);
    await waitFor(() => expect(body.queryByRole("dialog")).toBeNull());
    await expect(
      await body.findByRole("button", { name: "Close" })
    ).toBeVisible();
  },
};

export const ProgrammaticBounds: Story = {
  args: { document: goodnightDocument },
  decorators: [
    (Story) => (
      <div className="h-full w-[804px]">
        <Story />
      </div>
    ),
  ],
  play: async ({ canvas, canvasElement }) => {
    await placed(canvasElement);
    const right = node(canvasElement, "heat-low");
    const left = node(canvasElement, "windows-urgent");
    const frame = right.closest(".react-flow");
    if (!frame) {
      throw new Error("Missing canvas");
    }
    const bounds = frame.getBoundingClientRect();
    await userEvent.click(right);
    const close = await canvas.findByRole("button", { name: "Close" });
    const panel = close.closest("section");
    if (!panel) {
      throw new Error("Missing panel");
    }
    const fits = () => {
      const box = panel.getBoundingClientRect();
      expect(box.right).toBeLessThanOrEqual(bounds.right);
      expect(box.left - right.getBoundingClientRect().right).toBeCloseTo(20, 0);
    };
    await waitFor(fits);
    const before = left.getBoundingClientRect().y;
    await userEvent.keyboard("{Tab}");
    left.closest<HTMLElement>(".react-flow__node")?.focus();
    await waitFor(() => {
      expect(left.getBoundingClientRect().y).toBeLessThan(before);
      fits();
    });
    const fit = canvas.getByRole("button", { name: "Fit View" });
    const { width } = right.getBoundingClientRect();
    await userEvent.click(fit);
    await waitFor(() => {
      expect(right.getBoundingClientRect().width).toBeLessThan(width);
      fits();
    });
    const add = canvas.getByRole("button", { name: "Add Trigger" });
    const fitted = panel.getBoundingClientRect().left;
    await fireEvent.wheel(right, { deltaX: 1200 });
    await waitFor(() => {
      expect(panel.getBoundingClientRect().left).toBeLessThan(fitted);
      expect(panel.getBoundingClientRect().left).toBeGreaterThan(
        add.getBoundingClientRect().right
      );
      expectHit(add);
    });
    const panned = panel.getBoundingClientRect().left;
    await userEvent.click(fit);
    await waitFor(() => {
      expect(panel.getBoundingClientRect().left).toBeGreaterThan(panned);
      fits();
    });
    // At a small zoom the whole leftmost card can fit under the edit bar.
    await userEvent.click(close);
    await fireEvent.wheel(left, { deltaX: 180 });
    await waitFor(() =>
      expect(left.getBoundingClientRect().right).toBeLessThan(bounds.left + 210)
    );
    await userEvent.click(left);
    const reopened = await canvas.findByRole("button", { name: "Close" });
    const reopenedPanel = reopened.closest("section");
    if (!reopenedPanel) {
      throw new Error("Missing reopened inspector");
    }
    await waitFor(() => {
      expect(reopenedPanel.getBoundingClientRect().left).toBeGreaterThan(
        add.getBoundingClientRect().right
      );
      expectHit(add);
      expectHit(reopened);
    });
  },
};
