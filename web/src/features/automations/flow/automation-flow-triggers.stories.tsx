import type { Meta, StoryObj } from "@storybook/react-vite";
import {
  expect,
  fireEvent,
  fn,
  userEvent,
  waitFor,
  within,
} from "storybook/test";

import { hallwayDocument } from "../../../../.storybook/automation-graph-fixtures";
import { entityId } from "../../../../.storybook/fixtures";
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
      ).toHaveAccessibleName(/When: Every day at 5:30\s+PM/u);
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

const expectAddBesideInspector = async (canvasElement: HTMLElement) => {
  const canvas = within(canvasElement);
  const add = await canvas.findByRole("button", { name: "Add Trigger" });
  const close = await canvas.findByRole("button", { name: "Close" });
  const inspector = close.closest("section");
  const toolbar = canvas
    .getByRole("button", { name: "Undo" })
    .closest(".react-flow__panel");
  const frame = add.closest(".react-flow");
  if (!inspector || !toolbar || !frame) {
    throw new Error("Missing flow inspector, toolbar or frame");
  }
  await waitFor(() => {
    const button = add.getBoundingClientRect();
    const bounds = frame.getBoundingClientRect();
    const panel = inspector.getBoundingClientRect();
    expect(panel.right).toBeLessThanOrEqual(bounds.right);
    expect(button.left).toBeGreaterThanOrEqual(bounds.left);
    expect(button.right).toBeLessThanOrEqual(panel.left);
    expect(button.top).toBeGreaterThanOrEqual(
      toolbar.getBoundingClientRect().bottom
    );
    expectHit(add);
  });
};

export const EditOneAlternative: Story = {
  args: { mode: "edit", onChange: fn() },
  play: async ({ args, canvas, canvasElement }) => {
    await placed(canvasElement);
    const [dark, home, evening] = porchLights.definition.triggers;
    await userEvent.click(node(canvasElement, "#start/trigger/evening"));
    const time = await canvas.findByLabelText("Time");
    await expect(time).toHaveValue("17:30");
    await expectAddBesideInspector(canvasElement);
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
      await canvas.findByRole("combobox", { name: "Device" })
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

const expectAlignedPicker = (picker: HTMLElement, add: HTMLElement) => {
  const row = add.parentElement;
  if (!row) {
    throw new Error("Missing trigger picker row");
  }
  const bounds = row.getBoundingClientRect();
  const field = picker.getBoundingClientRect();
  const action = add.getBoundingClientRect();
  expect(field.left).toBeCloseTo(bounds.left, 0);
  expect(action.right).toBeCloseTo(bounds.right, 0);
  expect(field.top).toBeCloseTo(action.top, 0);
  expect(field.bottom).toBeCloseTo(action.bottom, 0);
  expect(field.height).toBeCloseTo(44, 0);
  expect(action.left - field.right).toBeCloseTo(8, 0);
};

/** Adding a morning schedule opens it for editing and keeps the dusk start. */
export const AddTrigger: Story = {
  args: { document: hallwayDocument, mode: "edit", onChange: fn() },
  play: async ({ args, canvas, canvasElement }) => {
    await placed(canvasElement);
    const dusk = /When: Every day at 5:30\s+PM/u;
    const existing = await canvas.findByRole("article", { name: dusk });
    const add = await canvas.findByRole("button", { name: "Add Trigger" });
    await waitFor(() => {
      const card = existing.getBoundingClientRect();
      const button = add.getBoundingClientRect();
      expect(button.left).toBeGreaterThan(card.right);
      expect(button.top).toBeLessThan(card.bottom);
      expect(button.bottom).toBeGreaterThan(card.top);
    });
    await userEvent.click(add);
    const picker = await canvas.findByRole("combobox", {
      name: "Trigger type",
    });
    const confirm = canvas.getByRole("button", { name: "Add" });
    await expect(picker).toHaveTextContent("Schedule");
    expectAlignedPicker(picker, confirm);
    await expect(args.onChange).not.toHaveBeenCalled();
    await userEvent.click(confirm);
    await expect(
      await canvas.findByRole("article", {
        name: /When: Every day at 7:00\s+AM/u,
      })
    ).toBeVisible();
    await expect(canvas.getByRole("article", { name: dusk })).toBeVisible();
    await waitFor(() =>
      expect(canvas.getByLabelText("Time")).toHaveValue("07:00")
    );
    await waitFor(() =>
      expect(canvas.getByRole("combobox", { name: "Schedule" })).toHaveFocus()
    );
    await expectAddBesideInspector(canvasElement);
    await expect(canvas.queryByLabelText("Trigger type")).toBeNull();
    await expect(canvas.queryByLabelText("Name")).toBeNull();
    await expect(args.onChange).toHaveBeenLastCalledWith(
      expect.objectContaining({
        definition: {
          ...hallwayDocument.definition,
          triggers: [
            ...hallwayDocument.definition.triggers,
            expect.objectContaining({ kind: "cron", expression: "0 7 * * *" }),
          ],
        },
      })
    );
  },
};

/** A middle Trigger's inspector can cover the last card on a smaller canvas. */
export const AddWithInspectorOpen: Story = {
  args: { mode: "edit", onChange: fn() },
  decorators: [
    (Story) => (
      <div className="h-full max-w-[804px]">
        <Story />
      </div>
    ),
  ],
  play: async ({ canvas, canvasElement }) => {
    await placed(canvasElement);
    await userEvent.click(node(canvasElement, "#start/trigger/home"));
    await expectAddBesideInspector(canvasElement);
    await userEvent.click(canvas.getByRole("button", { name: "Add Trigger" }));
    await userEvent.click(await canvas.findByRole("button", { name: "Add" }));
    await expect(await canvas.findByLabelText("Time")).toHaveValue("07:00");
    await expectAddBesideInspector(canvasElement);
  },
};

const manual = readAutomationDocument(
  '{"name":"Morning","enabled":false,"triggers":[],"steps":[{"id":"wait","kind":"delay","duration_ms":1000}]}'
);

export const FirstTriggerOnPhone: Story = {
  globals: phone,
  args: { document: manual, mode: "edit", onChange: fn() },
  play: async ({ args, canvas, canvasElement }) => {
    await placed(canvasElement);
    const add = await canvas.findByRole("button", { name: "Add Trigger" });
    const doc = canvasElement.ownerDocument;
    await waitFor(() => expectHit(add));
    await userEvent.click(add);
    const sheet = within(await within(doc.body).findByRole("dialog"));
    const picker = await sheet.findByRole("combobox", { name: "Trigger type" });
    const confirm = sheet.getByRole("button", { name: "Add" });
    expectAlignedPicker(picker, confirm);
    await userEvent.click(confirm);
    await expect(await sheet.findByLabelText("Time")).toHaveValue("07:00");
    await expectNoHorizontalOverflow(canvasElement);
    await userEvent.click(sheet.getByRole("button", { name: "Close" }));
    await userEvent.click(await canvas.findByRole("button", { name: "Undo" }));
    await waitFor(() => expect(args.onChange).toHaveBeenLastCalledWith(manual));
    await expect(
      await canvas.findByRole("article", { name: /^When: Only when started/u })
    ).toBeVisible();
  },
};

export const IndependentSettings: Story = {
  args: { document: manual, mode: "edit", onChange: fn() },
  play: async ({ args, canvas, canvasElement }) => {
    await placed(canvasElement);
    await userEvent.click(
      canvas.getByRole("button", { name: "Automation settings" })
    );
    await userEvent.click(
      await canvas.findByRole("switch", { name: "Automatic Runs" })
    );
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
            enabled: true,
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
  "triggers":[{"id":"garage","kind":"held_state","entity_id":"${entityId(706)}","for_seconds":60,
    "comparisons":[{"value_pointer":"/position","operator":"gt","operand":0}]}],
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
    await expect(await canvas.findByLabelText("Position (%)")).toHaveValue("0");
    await clickChoice(canvasElement, "Reading", "Motion");
    await expect(
      await canvas.findByRole("combobox", { name: "State" })
    ).toHaveTextContent("Idle");
    await clickChoice(canvasElement, "State", "Opening");
    await waitFor(() =>
      expect(args.onChange).toHaveBeenLastCalledWith(
        expect.objectContaining({
          definition: expect.objectContaining({
            triggers: [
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
