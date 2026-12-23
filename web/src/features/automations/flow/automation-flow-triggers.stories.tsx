import type { Meta, StoryObj } from "@storybook/react-vite";
import {
  expect,
  fireEvent,
  fn,
  userEvent,
  waitFor,
  within,
} from "storybook/test";

import { destinationId } from "../../../../.storybook/automation-fixtures";
import {
  hallwayDocument,
  triggerHousehold,
} from "../../../../.storybook/automation-graph-fixtures";
import {
  deviceId,
  entityId,
  fixtureEntity,
} from "../../../../.storybook/fixtures";
import { coreFixture } from "../../../../.storybook/msw-handlers";
import { expectNoHorizontalOverflow } from "../../../../.storybook/play";
import { readAutomationDocument } from "../document";
import { AutomationFlow } from "./automation-flow";
import {
  clickChoice,
  flowMeta,
  node,
  phone,
  placed,
} from "./flow-story-helpers";

const porchLights = readAutomationDocument(`{
  "name": "Light the porch",
  "enabled": true,
  "triggers": [
    {
      "id": "dark",
      "kind": "observation",
      "entity_id": "${entityId(703)}",
      "dispositions": ["applied"],
      "previous_comparisons": [{"value_pointer": "", "operator": "gte", "operand": 10}],
      "comparisons": [{"value_pointer": "", "operator": "lt", "operand": 10}]
    },
    {
      "id": "home",
      "kind": "observation",
      "entity_id": "${entityId(713)}",
      "dispositions": ["applied"],
      "previous_comparisons": [{"value_pointer": "", "operator": "eq", "operand": true}],
      "comparisons": [{"value_pointer": "", "operator": "eq", "operand": false}]
    },
    {"id": "evening", "kind": "cron", "expression": "30 17 * * *"}
  ],
  "steps": [
    {
      "id": "porch-on",
      "kind": "command",
      "entity_id": "${entityId(702)}",
      "operation": "set",
      "parameters": {"value": true}
    }
  ]
}`);

const meta = {
  title: "Components/Automations/Flow/Triggers",
  component: AutomationFlow,
  tags: ["ai-generated"],
  decorators: flowMeta.decorators,
  beforeEach: flowMeta.beforeEach,
  parameters: flowMeta.parameters,
  args: {
    document: porchLights,
    variant: "panel",
    headingLevel: 2,
    showHeading: true,
  },
} satisfies Meta<typeof AutomationFlow>;
export default meta;
type Story = StoryObj<typeof meta>;

/** Each alternative starts the same porch light action. */
export const MixedStarts: Story = {
  play: async ({ canvas, canvasElement }) => {
    await placed(canvasElement);
    await waitFor(() => {
      expect(canvas.queryByRole("button", { name: "Add Trigger" })).toBeNull();
      expect(canvas.getAllByRole("article", { name: /^When:/u })).toHaveLength(
        3
      );
      expect(node(canvasElement, "#start/trigger/dark")).toHaveAccessibleName(
        /When: Illuminance, drops below 10\s+lx/u
      );
      expect(node(canvasElement, "#start/trigger/home")).toHaveAccessibleName(
        "When: Away mode, turns off"
      );
      expect(
        node(canvasElement, "#start/trigger/evening")
      ).toHaveAccessibleName(/When: it's 5:30\s+PM every day/u);
    });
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

const trackAddTrigger = async (canvasElement: HTMLElement) => {
  const canvas = within(canvasElement);
  const add = await canvas.findByRole("button", { name: "Add Trigger" });
  const json = canvas.getByRole("button", { name: "JSON" });
  await waitFor(() => expectHit(add));
  const initial = add.getBoundingClientRect();
  const expectStable = () => {
    const button = add.getBoundingClientRect();
    expect(button.left).toBeCloseTo(initial.left, 0);
    expect(button.top).toBeCloseTo(initial.top, 0);
    expect(button.left).toBeGreaterThanOrEqual(
      json.getBoundingClientRect().right
    );
    expect(button.top).toBeCloseTo(json.getBoundingClientRect().top, 0);
    expect(add).toHaveTextContent("Add Trigger");
    expectHit(add);
  };
  return { add, expectStable };
};

export const EditOneAlternative: Story = {
  args: { mode: "edit", onChange: fn() },
  play: async ({ args, canvas, canvasElement }) => {
    await placed(canvasElement);
    const { expectStable } = await trackAddTrigger(canvasElement);
    const [dark, home, evening] = porchLights.definition.triggers;
    await userEvent.click(node(canvasElement, "#start/trigger/evening"));
    const time = await canvas.findByLabelText("Time");
    await expect(time).toHaveValue("17:30");
    await waitFor(expectStable);
    await expect(canvas.queryByLabelText("Name")).toBeNull();
    await expect(canvas.queryByLabelText("Trigger type")).toBeNull();
    await expect(
      canvas.queryByRole("switch", { name: "Automatic Runs" })
    ).toBeNull();
    await expect(
      canvas.queryByText("Edit the whole Automation as JSON")
    ).toBeNull();
    await fireEvent.change(time, { target: { value: "18:15" } });
    await waitFor(() =>
      expect(args.onChange).toHaveBeenLastCalledWith(
        expect.objectContaining({
          definition: {
            ...porchLights.definition,
            triggers: [dark, home, { ...evening, expression: "15 18 * * *" }],
          },
        })
      )
    );
  },
};

/** Removing the middle start leaves its neighbours intact. Undo restores it. */
export const RemoveSecondTrigger: Story = {
  args: { mode: "edit", onChange: fn() },
  play: async ({ args, canvas, canvasElement }) => {
    await placed(canvasElement);
    const [dark, , evening] = porchLights.definition.triggers;
    const home = "When: Away mode, turns off";
    await canvas.findByRole("article", { name: home });
    await userEvent.click(node(canvasElement, "#start/trigger/home"));
    await expect(
      await canvas.findByRole("combobox", { name: "Entity" })
    ).toHaveTextContent("Away mode");
    await userEvent.click(
      canvas.getByRole("button", { name: "Remove Trigger" })
    );
    await waitFor(() => {
      expect(args.onChange).toHaveBeenLastCalledWith(
        expect.objectContaining({
          definition: { ...porchLights.definition, triggers: [dark, evening] },
        })
      );
      expect(canvas.queryByRole("article", { name: home })).toBeNull();
      expect(node(canvasElement, "#start/trigger/dark")).toHaveAccessibleName(
        /When: Illuminance, drops below 10\s+lx/u
      );
    });
    await userEvent.click(canvas.getByRole("button", { name: "Undo" }));
    await waitFor(() =>
      expect(args.onChange).toHaveBeenLastCalledWith(porchLights)
    );
    await expect(
      await canvas.findByRole("article", { name: home })
    ).toBeVisible();
    await expect(
      canvas.queryByRole("button", { name: "Remove Trigger" })
    ).toBeNull();
  },
};

const beginTrigger = async (canvasElement: HTMLElement, kind: string) => {
  const { add, expectStable } = await trackAddTrigger(canvasElement);
  await userEvent.click(add);
  const picker = await within(canvasElement).findByRole("combobox", {
    name: "Trigger type",
  });
  const form = picker.closest("section");
  if (!form) {
    throw new Error("Missing Trigger form");
  }
  const panel = within(form);
  await expect(picker).toHaveTextContent("Choose…");
  await expect(panel.queryAllByRole("definition")).toHaveLength(0);
  await expect(panel.queryAllByRole("button")).toHaveLength(0);
  await clickChoice(canvasElement, "Trigger type", kind);
  const confirm = panel.getByRole("button", { name: "Add Trigger" });
  const cancel = panel.getByRole("button", { name: "Cancel" });
  await expect(confirm).toBeDisabled();
  await waitFor(() => {
    const field = picker.getBoundingClientRect();
    const action = confirm.getBoundingClientRect();
    const dismiss = cancel.getBoundingClientRect();
    expect(field.height).toBeCloseTo(
      window.matchMedia("(pointer: coarse)").matches ? 44 : 32,
      0
    );
    expect(field.right).toBeCloseTo(form.getBoundingClientRect().right, 0);
    expect(dismiss.height).toBeCloseTo(44, 0);
    expect(action.height).toBeCloseTo(44, 0);
    expect(action.left).toBeCloseTo(field.left, 0);
    expect(action.top).toBeGreaterThan(field.bottom);
    expect(action.top).toBeCloseTo(dismiss.top, 0);
    expect(dismiss.left - action.right).toBeCloseTo(8, 0);
    expect(dismiss.right).toBeLessThanOrEqual(field.right);
  });
  const preview = async (sentence: string) => {
    await expect(await panel.findByText(sentence)).toHaveAttribute(
      "aria-live",
      "polite"
    );
    await expect(form.scrollWidth).toBeLessThanOrEqual(form.clientWidth);
    await expectNoHorizontalOverflow(form);
    await expect(confirm).toBeEnabled();
    confirm.scrollIntoView({ block: "nearest" });
    await waitFor(() => expectHit(confirm));
  };
  return { add, cancel, confirm, expectStable, panel, preview };
};

/** Adding a morning schedule opens it for editing and keeps the dusk start. */
export const AddTrigger: Story = {
  args: { document: hallwayDocument, mode: "edit", onChange: fn() },
  play: async ({ args, canvas, canvasElement }) => {
    await placed(canvasElement);
    const dusk = /When: it's 5:30\s+PM every day/u;
    await canvas.findByRole("article", { name: dusk });
    const { confirm, expectStable, preview, panel } = await beginTrigger(
      canvasElement,
      "Schedule"
    );
    await waitFor(expectStable);
    await clickChoice(canvasElement, "Schedule", "Selected days");
    await fireEvent.change(panel.getByLabelText("Time"), {
      target: { value: "07:15" },
    });
    await expect(confirm).toBeDisabled();
    await userEvent.click(panel.getByRole("checkbox", { name: "Monday" }));
    await userEvent.click(panel.getByRole("checkbox", { name: "Thursday" }));
    await expect(
      await panel.findByText("Household time (America/New_York)")
    ).toBeVisible();
    await preview("When it's 7:15 AM on Monday and Thursday.");
    await expect(args.onChange).not.toHaveBeenCalled();
    await expect(
      canvas.getAllByRole("article", { name: /^When:/u })
    ).toHaveLength(1);
    confirm.focus();
    await userEvent.keyboard("{Enter}");
    const morning = /When: it's 7:15\s+AM on Monday and Thursday/u;
    await expect(
      await canvas.findByRole("article", { name: morning })
    ).toBeVisible();
    await expect(canvas.getByRole("article", { name: dusk })).toBeVisible();
    await waitFor(() =>
      expect(canvas.getByLabelText("Time")).toHaveValue("07:15")
    );
    await waitFor(() =>
      expect(canvas.getByRole("combobox", { name: "Schedule" })).toHaveFocus()
    );
    await waitFor(expectStable);
    await expect(canvas.queryByLabelText("Trigger type")).toBeNull();
    await expect(canvas.queryByLabelText("Name")).toBeNull();
    await expect(args.onChange).toHaveBeenCalledTimes(1);
    const added = expect.objectContaining({
      definition: {
        ...hallwayDocument.definition,
        triggers: [
          ...hallwayDocument.definition.triggers,
          expect.objectContaining({
            kind: "cron",
            expression: "15 7 * * MON,THU",
          }),
        ],
      },
    });
    await expect(args.onChange).toHaveBeenLastCalledWith(added);
    await userEvent.click(canvas.getByRole("button", { name: "Undo" }));
    await waitFor(() =>
      expect(args.onChange).toHaveBeenLastCalledWith(hallwayDocument)
    );
    await expect(canvas.queryByRole("article", { name: morning })).toBeNull();
    await userEvent.click(canvas.getByRole("button", { name: "Redo" }));
    await expect(
      await canvas.findByRole("article", { name: morning })
    ).toBeVisible();
    await expect(args.onChange).toHaveBeenLastCalledWith(added);
  },
};

const manual = readAutomationDocument(
  '{"name":"Morning","enabled":false,"triggers":[],"steps":[{"id":"wait","kind":"delay","duration_ms":1000}]}'
);

const firstTrigger = (trigger: Record<string, unknown>) =>
  expect.objectContaining({
    definition: {
      ...manual.definition,
      triggers: [expect.objectContaining(trigger)],
    },
  });

/** The same unfinished schedule moves from inspector to sheet and back. */
export const ResizeNewTrigger: Story = {
  decorators: [
    (Story) => (
      <div data-slot="test-host" className="h-full">
        <Story />
      </div>
    ),
  ],
  args: {
    document: manual,
    mode: "edit",
    onChange: fn(),
    onValidityChange: fn(),
  },
  play: async ({ args, canvas, canvasElement }) => {
    await placed(canvasElement);
    const { panel } = await beginTrigger(canvasElement, "Schedule");
    const time = panel.getByLabelText("Time");
    const host = time.closest<HTMLElement>('[data-slot="test-host"]');
    if (!host) {
      throw new Error("Missing resizable host");
    }
    await expect(host.clientWidth).toBeGreaterThan(760);
    await clickChoice(canvasElement, "Schedule", "Selected days");
    await fireEvent.change(time, { target: { value: "07:15" } });
    const body = within(canvasElement.ownerDocument.body);
    host.style.width = "350px";
    const dialog = await body.findByRole("dialog", { name: "Add Trigger" });
    const sheet = within(dialog);
    await expect(host.clientWidth).toBe(350);
    await expect(sheet.getByLabelText("Time")).toHaveValue("07:15");
    await expect(
      sheet.getByRole("button", { name: "Add Trigger" })
    ).toBeDisabled();
    await userEvent.click(sheet.getByRole("checkbox", { name: "Monday" }));
    await expect(
      sheet.getByRole("button", { name: "Add Trigger" })
    ).toBeEnabled();
    await expect(dialog.scrollWidth).toBeLessThanOrEqual(dialog.clientWidth);
    host.style.width = "";
    await waitFor(() => expect(body.queryByRole("dialog")).toBeNull());
    const inspector = within(
      await canvas.findByRole("region", { name: "Add Trigger" })
    );
    await expect(host.clientWidth).toBeGreaterThan(760);
    await expect(inspector.getByLabelText("Time")).toHaveValue("07:15");
    await expect(
      inspector.getByRole("checkbox", { name: "Monday" })
    ).toBeChecked();
    await expect(args.onValidityChange).not.toHaveBeenCalledWith(false);
    await expect(args.onChange).not.toHaveBeenCalled();
    await userEvent.click(
      inspector.getByRole("button", { name: "Add Trigger" })
    );
    await waitFor(() =>
      expect(args.onChange).toHaveBeenCalledWith(
        firstTrigger({ kind: "cron", expression: "15 7 * * MON" })
      )
    );
    await canvas.findByRole("button", { name: "Remove Trigger" });
    const next = await beginTrigger(canvasElement, "Schedule");
    await expect(next.panel.getByLabelText("Time")).toHaveValue("");
    await userEvent.click(next.cancel);
  },
};

const fullSchedule = readAutomationDocument(
  JSON.stringify({
    name: "Morning",
    enabled: false,
    steps: [{ id: "wait", kind: "delay", duration_ms: 1000 }],
    triggers: Array.from({ length: 32 }, (_, minute) => ({
      id: `morning-${minute}`,
      kind: "cron",
      expression: `${minute} 7 * * *`,
    })),
  })
);

export const TriggerLimit: Story = {
  args: { document: fullSchedule, mode: "edit", onChange: fn() },
  play: async ({ args, canvas, canvasElement }) => {
    await placed(canvasElement);
    const { panel, confirm, cancel } = await beginTrigger(
      canvasElement,
      "Schedule"
    );
    await fireEvent.change(panel.getByLabelText("Time"), {
      target: { value: "09:00" },
    });
    await expect(panel.getByText(/at most 32 Triggers/u)).toBeVisible();
    await expect(panel.getByLabelText("Time")).toHaveValue("09:00");
    await expect(confirm).toBeDisabled();
    await userEvent.click(cancel);
    await expect(args.onChange).not.toHaveBeenCalled();
    await expect(canvas.getByRole("button", { name: "Undo" })).toBeDisabled();
  },
};

export const ReferencedTrigger: Story = {
  args: {
    document: readAutomationDocument(`{
      "name": "Wait after breakfast",
      "enabled": true,
      "triggers": [{"id":"morning","kind":"cron","expression":"0 7 * * *"}],
      "steps": [{
        "id": "if",
        "kind": "if",
        "conditions": {"id":"started","kind":"trigger","trigger_ids":["morning"]},
        "then": [{"id":"wait","kind":"delay","duration_ms":1000}]
      }]
    }`),
    mode: "edit",
    onChange: fn(),
  },
  play: async ({ args, canvas, canvasElement }) => {
    await placed(canvasElement);
    const start = await canvas.findByRole("article", { name: /^When:/u });
    await userEvent.click(start);
    await userEvent.click(
      await canvas.findByRole("button", { name: "Remove Trigger" })
    );
    const notice = await canvas.findByRole("alert");
    await expect(notice).toBeVisible();
    await expect(notice).toHaveTextContent("Choose an existing Trigger ID.");
    await expect(start).toBeVisible();
    await expect(canvas.getByLabelText("Time")).toHaveValue("07:00");
    await expect(args.onChange).not.toHaveBeenCalled();
    await expect(canvas.getByRole("button", { name: "Undo" })).toBeDisabled();
  },
};

export const AddReading: Story = {
  parameters: triggerHousehold,
  args: { document: manual, mode: "edit", onChange: fn() },
  play: async ({ args, canvas, canvasElement }) => {
    await placed(canvasElement);
    const { preview, confirm, panel } = await beginTrigger(
      canvasElement,
      "Device reading"
    );
    await clickChoice(canvasElement, "Device", "Bedroom sensor");
    await clickChoice(canvasElement, "Entity", "Bedroom temperature");
    await clickChoice(canvasElement, "Start when", "Rises above");
    await expect(confirm).toBeDisabled();
    await userEvent.type(panel.getByLabelText("Value · °C"), "25");
    await preview("When Bedroom temperature rises above 25 °C.");
    await expect(args.onChange).not.toHaveBeenCalled();
    await userEvent.click(confirm);
    await expect(
      await canvas.findByRole("article", {
        name: "When: Bedroom temperature, rises above 25 °C",
      })
    ).toBeVisible();
    await expect(args.onChange).toHaveBeenCalledTimes(1);
    await expect(args.onChange).toHaveBeenCalledWith(
      firstTrigger({
        kind: "observation",
        entity_id: entityId(114),
        dispositions: ["applied"],
        previous_comparisons: [
          { value_pointer: "", operator: "lte", operand: 25_000 },
        ],
        comparisons: [{ value_pointer: "", operator: "gt", operand: 25_000 }],
      })
    );
  },
};

const chooseStageField = async (
  canvasElement: HTMLElement,
  label: string,
  option: string
) => {
  const control = await within(canvasElement).findByRole("combobox", {
    name: label,
  });
  control.scrollIntoView({ block: "center" });
  await clickChoice(canvasElement, label, option);
};

export const AddSingleStage: Story = {
  parameters: triggerHousehold,
  args: { document: manual, mode: "edit", onChange: fn() },
  play: async ({ args, canvas, canvasElement }) => {
    await placed(canvasElement);
    const { preview, confirm, panel } = await beginTrigger(
      canvasElement,
      "Sequence"
    );
    await chooseStageField(canvasElement, "Device", "Porch switch");
    await chooseStageField(canvasElement, "Entity", "Porch light");
    await chooseStageField(canvasElement, "Comparison", "Is");
    await chooseStageField(canvasElement, "Value", "On");
    await chooseStageField(canvasElement, "Unit", "Minutes");
    await expect(confirm).toBeDisabled();
    await userEvent.type(panel.getByLabelText("Duration"), "5");
    const timing = panel.getByRole("button", { name: "Timing details" });
    await userEvent.click(timing);
    await expect(
      await panel.findByText(/at most 30 seconds old/u)
    ).toBeVisible();
    await expect(
      panel.getByText(/restart cancels pending waits/iu)
    ).toBeVisible();
    await userEvent.click(timing);
    await preview("When Porch switch (Porch light) stays on for 5 minutes.");
    await expect(args.onChange).not.toHaveBeenCalled();
    await userEvent.click(confirm);
    await expect(
      await canvas.findByRole("article", {
        name: "When: Porch switch (Porch light), stays on for 5 minutes",
      })
    ).toBeVisible();
    await expect(args.onChange).toHaveBeenCalledTimes(1);
    await expect(args.onChange).toHaveBeenCalledWith(
      firstTrigger({
        kind: "sequence",
        stages: [
          {
            entity_id: entityId(702),
            for_seconds: 300,
            comparisons: [{ value_pointer: "", operator: "eq", operand: true }],
          },
        ],
      })
    );
  },
};

/** The action stays reachable while a narrow desktop inspector changes cards. */
export const AddWithInspectorOpen: Story = {
  args: { mode: "edit", onChange: fn() },
  decorators: [
    (Story) => (
      <div className="h-full max-w-[804px]">
        <Story />
      </div>
    ),
  ],
  play: async ({ args, canvas, canvasElement }) => {
    await placed(canvasElement);
    const { add, expectStable } = await trackAddTrigger(canvasElement);
    await userEvent.click(node(canvasElement, "#start/trigger/home"));
    await canvas.findByRole("button", { name: "Remove Trigger" });
    await waitFor(expectStable);
    const { cancel, panel, preview } = await beginTrigger(
      canvasElement,
      "Schedule"
    );
    await fireEvent.change(panel.getByLabelText("Time"), {
      target: { value: "08:00" },
    });
    await preview("When it's 8:00 AM every day.");
    await waitFor(expectStable);
    await userEvent.click(cancel);
    await waitFor(() => expect(add).toHaveFocus());
    await expect(canvas.getByRole("button", { name: "Undo" })).toBeDisabled();
    await expect(args.onChange).not.toHaveBeenCalled();
    await userEvent.keyboard("{Enter}");
    await expect(
      await canvas.findByLabelText("Trigger type")
    ).toHaveTextContent("Choose…");
    await userEvent.click(canvas.getByRole("button", { name: "Close" }));
    await expect(add).toHaveFocus();
    await waitFor(expectStable);
    const next = await beginTrigger(canvasElement, "Schedule");
    await expect(next.panel.getByLabelText("Time")).toHaveValue("");
    await fireEvent.change(next.panel.getByLabelText("Time"), {
      target: { value: "07:00" },
    });
    await next.preview("When it's 7:00 AM every day.");
    await userEvent.click(next.confirm);
    await canvas.findByRole("button", { name: "Remove Trigger" });
    await expect(canvas.getByLabelText("Time")).toHaveValue("07:00");
    await expect(args.onChange).toHaveBeenCalledTimes(1);
    await waitFor(expectStable);
  },
};

export const FirstTriggerOnPhone: Story = {
  globals: phone,
  parameters: triggerHousehold,
  args: { document: manual, mode: "edit", onChange: fn() },
  play: async ({ args, canvas, canvasElement }) => {
    await placed(canvasElement);
    await expectNoHorizontalOverflow(canvasElement);
    const { add, preview, confirm, expectStable } = await beginTrigger(
      canvasElement,
      "Device event"
    );
    const dialog = await within(canvasElement.ownerDocument.body).findByRole(
      "dialog"
    );
    const sheet = within(dialog);
    await clickChoice(canvasElement, "Device", "Hall button");
    await clickChoice(canvasElement, "Entity", "Hall button");
    await expect(confirm).toBeDisabled();
    await clickChoice(canvasElement, "Event", "Double press");
    await preview("When Hall button sends “Double press”.");
    await expect(args.onChange).not.toHaveBeenCalled();
    await userEvent.click(confirm);
    await expect(
      await sheet.findByRole("button", { name: "Remove Trigger" })
    ).toBeVisible();
    await expect(
      sheet.getByRole("combobox", { name: "Event" })
    ).toHaveTextContent("Double press");
    await expect(dialog.scrollWidth).toBeLessThanOrEqual(dialog.clientWidth);
    await expectNoHorizontalOverflow(canvasElement);
    await expect(args.onChange).toHaveBeenCalledTimes(1);
    await expect(args.onChange).toHaveBeenCalledWith(
      firstTrigger({
        kind: "entity_event",
        entity_id: entityId(716),
        event_name: "double_press",
      })
    );
    await userEvent.click(sheet.getByRole("button", { name: "Close" }));
    await waitFor(() => expect(add).toHaveFocus());
    await waitFor(expectStable);
    await expect(
      await canvas.findByRole("article", {
        name: "When: Hall button, sends “Double press”",
      })
    ).toBeVisible();
    await userEvent.click(await canvas.findByRole("button", { name: "Undo" }));
    await waitFor(() => expect(args.onChange).toHaveBeenLastCalledWith(manual));
    await expect(
      await canvas.findByRole("article", {
        name: "When: Only when started by hand or by another Automation",
      })
    ).toBeVisible();
  },
};

const multipleTimes = readAutomationDocument(`{
  "name": "Two mornings",
  "enabled": true,
  "triggers": [{"id":"twice","kind":"cron","expression":"0 7,9 * * MON,FRI"}],
  "steps": [{"id":"wait","kind":"delay","duration_ms":1000}]
}`);

export const ReplaceAdvancedSchedule: Story = {
  args: { document: multipleTimes, mode: "edit", onChange: fn() },
  play: async ({ args, canvas, canvasElement }) => {
    await placed(canvasElement);
    await userEvent.click(
      await canvas.findByRole("article", { name: /^When:/u })
    );
    const expression = "0 7,9 * * MON,FRI";
    const propose = async () => {
      await expect(await canvas.findByLabelText("Exact cron")).toHaveValue(
        expression
      );
      await clickChoice(canvasElement, "Schedule", "Weekdays");
      const time = canvas.getByLabelText("Time");
      await expect(time).toHaveValue("");
      const replace = canvas.getByRole("button", { name: "Replace" });
      await expect(replace).toBeDisabled();
      await fireEvent.change(time, { target: { value: "08:30" } });
      await expect(canvas.getByText("Original")).toBeVisible();
      await expect(canvas.getByText("Proposed")).toBeVisible();
      await expect(
        canvas.getByText("When it's 8:30 AM on weekdays.")
      ).toBeVisible();
      await expect(args.onChange).not.toHaveBeenCalled();
      return replace;
    };
    await propose();
    await userEvent.click(canvas.getByRole("button", { name: "Cancel" }));
    await userEvent.click(await propose());
    await expect(args.onChange).toHaveBeenCalledTimes(1);
    await expect(args.onChange).toHaveBeenCalledWith(
      expect.objectContaining({
        definition: {
          ...multipleTimes.definition,
          triggers: [
            { id: "twice", kind: "cron", expression: "30 8 * * MON-FRI" },
          ],
        },
      })
    );
    await userEvent.click(canvas.getByRole("button", { name: "Undo" }));
    await waitFor(() =>
      expect(args.onChange).toHaveBeenLastCalledWith(multipleTimes)
    );
  },
};

export const IndependentSettings: Story = {
  args: { document: manual, mode: "edit", onChange: fn() },
  play: async ({ args, canvas, canvasElement }) => {
    await placed(canvasElement);
    await userEvent.click(
      canvas.getByRole("button", { name: "Automation settings" })
    );
    await expect(await canvas.findByText("Off")).toBeVisible();
    await expect(
      canvas.queryByRole("switch", { name: "Automatic Runs" })
    ).toBeNull();
    const add = await canvas.findByRole("button", { name: "Add an Only if" });
    await waitFor(() => expect(add).toBeEnabled());
    await userEvent.click(add);
    await expect(
      await canvas.findByRole("button", { name: "Remove Only if" })
    ).toBeVisible();
    await waitFor(() =>
      expect(args.onChange).toHaveBeenLastCalledWith(
        expect.objectContaining({
          definition: expect.objectContaining({
            enabled: false,
            triggers: [],
            conditions: expect.anything(),
          }),
        })
      )
    );
  },
};

const garage = readAutomationDocument(`{
  "name":"Check the garage",
  "enabled":true,
  "triggers":[{"id":"garage","kind":"sequence","stages":[{"entity_id":"${entityId(706)}","for_seconds":60,
    "comparisons":[{"value_pointer":"/position","operator":"gt","operand":0}]}]}],
  "conditions":{"id":"check","kind":"entity_state","entity_id":"${entityId(705)}","value_pointer":"","operator":"ne","operand":"locked"},
  "steps":[{"id":"wait","kind":"delay","duration_ms":1000}]
}`);

export const GarageMotion: Story = {
  args: { document: garage, mode: "edit", onChange: fn() },
  play: async ({ args, canvas, canvasElement }) => {
    await placed(canvasElement);
    await userEvent.click(
      await canvas.findByRole("article", { name: /^When: Garage door/u })
    );
    await expect(await canvas.findByLabelText("Value · %")).toHaveValue("0");
    await chooseStageField(canvasElement, "Reading", "Motion");
    const replace = await canvas.findByRole("button", { name: "Replace" });
    await expect(replace).toBeDisabled();
    await chooseStageField(canvasElement, "Comparison", "Is");
    await chooseStageField(canvasElement, "Value", "Opening");
    await expect(canvas.getByText("Original")).toBeVisible();
    await expect(canvas.getByText("Proposed")).toBeVisible();
    await expect(args.onChange).not.toHaveBeenCalled();
    await userEvent.click(replace);
    await waitFor(() =>
      expect(args.onChange).toHaveBeenLastCalledWith(
        expect.objectContaining({
          definition: expect.objectContaining({
            triggers: [
              expect.objectContaining({
                stages: [
                  expect.objectContaining({
                    comparisons: [
                      {
                        value_pointer: "/motion",
                        operator: "eq",
                        operand: "opening",
                      },
                    ],
                  }),
                ],
              }),
            ],
          }),
        })
      )
    );
  },
};

export const DoorCondition: Story = {
  args: { document: garage, mode: "edit", onChange: fn() },
  play: async ({ args, canvas, canvasElement }) => {
    await placed(canvasElement);
    await userEvent.click(
      await canvas.findByRole("article", { name: /^Only if: Front door/u })
    );
    await expect(
      await canvas.findByRole("combobox", { name: "State" })
    ).toHaveTextContent("Locked");
    await expect(
      canvas.queryByRole("combobox", { name: "Reading" })
    ).toBeNull();
    await clickChoice(canvasElement, "Comparison", "Is");
    await waitFor(() =>
      expect(args.onChange).toHaveBeenLastCalledWith(
        expect.objectContaining({
          definition: expect.objectContaining({
            conditions: expect.objectContaining({
              operator: "eq",
              operand: "locked",
            }),
          }),
        })
      )
    );
  },
};

export const AddSequence: Story = {
  parameters: triggerHousehold,
  args: { document: manual, mode: "edit", onChange: fn() },
  play: async ({ canvasElement }) => {
    await placed(canvasElement);
    const { panel, confirm } = await beginTrigger(canvasElement, "Sequence");
    const stages = () => panel.getAllByRole("group", { name: /^Stage \d+$/u });
    await expect(stages()).toHaveLength(1);
    await expect(panel.queryByLabelText("Limit time to finish")).toBeNull();
    await userEvent.click(panel.getByRole("button", { name: "Add stage" }));
    await expect(stages()).toHaveLength(2);
    await userEvent.click(panel.getByLabelText("Limit time to finish"));
    await userEvent.click(panel.getByRole("button", { name: "Add stage" }));
    await expect(stages()).toHaveLength(3);
    const last = within(stages()[2]);
    await userEvent.type(last.getByLabelText("Duration"), "15");
    await userEvent.click(last.getByRole("button", { name: "Move up" }));
    await expect(within(stages()[1]).getByLabelText("Duration")).toHaveValue(
      "15"
    );
    await userEvent.click(
      within(stages()[0]).getByRole("button", { name: "Remove stage" })
    );
    await expect(stages()).toHaveLength(2);
    await userEvent.click(
      within(stages()[1]).getByRole("button", { name: "Remove stage" })
    );
    await expect(stages()).toHaveLength(1);
    await expect(panel.queryByLabelText("Limit time to finish")).toBeNull();
    await expect(confirm).toBeDisabled();
  },
};

const dryer = readAutomationDocument(`{
  "name": "Let me know when the dryer finishes",
  "enabled": true,
  "triggers": [{
    "id": "cycle", "kind": "sequence", "within_seconds": 14400,
    "stages": [
      {
        "entity_id": "${entityId(821)}", "for_seconds": 15,
        "comparisons": [{"value_pointer": "", "operator": "eq", "operand": true}]
      },
      {
        "entity_id": "${entityId(821)}", "for_seconds": 60,
        "comparisons": [{"value_pointer": "", "operator": "eq", "operand": false}]
      }
    ]
  }],
  "steps": [{
    "id": "laundry-ready", "kind": "notification", "destination_id": "${destinationId}",
    "title": "Laundry", "message": "The dryer has stopped."
  }]
}`);
const dryerDefinition = structuredClone(dryer.definition);

export const DryerCycle: Story = {
  args: { document: dryer },
  parameters: coreFixture({
    entities: [
      fixtureEntity(1, {
        id: entityId(821),
        device_id: deviceId(821),
        name: "Vibration",
        adapter_name: "Vibration",
        support: { state: { binary_kind: "vibration" }, operations: {} },
      }),
    ],
    extraDevices: [
      {
        id: deviceId(821),
        kind: "device",
        name: "Dryer",
        adapter_name: "Dryer",
        name_override: null,
      },
    ],
  }),
  play: async ({ args, canvasElement }) => {
    await placed(canvasElement);
    await waitFor(() => {
      const card = node(canvasElement, "#start");
      expect(card.textContent?.match(/Dryer/gu)).toHaveLength(1);
      expect(card).toHaveTextContent(
        "Vibrating for 15 seconds → Still for 1 minute"
      );
      expect(card).toHaveTextContent(/within 4 hours of stage 1/iu);
    });
    await expect(args.document.definition).toEqual(dryerDefinition);
  },
};
