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

import { destinationId } from "../../../../.storybook/automation-fixtures";
import {
  goodnightDocument,
  hallwayDocument,
  porchDocument,
} from "../../../../.storybook/automation-graph-fixtures";
import {
  deviceId,
  entityId,
  fixtureEntity,
} from "../../../../.storybook/fixtures";
import { coreFixture } from "../../../../.storybook/msw-handlers";
import { editAutomationDocument, readAutomationDocument } from "../document";
import { AutomationFlow } from "./automation-flow";
import {
  cards,
  clickChoice,
  flowMeta,
  node,
  placed,
} from "./flow-story-helpers";

const meta = {
  title: "Components/Automations/Flow/Conditions",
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
  parameters: flowMeta.parameters,
} satisfies Meta<typeof AutomationFlow>;
export default meta;
type Story = StoryObj<typeof meta>;

const office = readAutomationDocument(`{
  "name": "Office air CO2 light",
  "enabled": true,
  "triggers": [
    {
      "id": "clear", "kind": "observation", "entity_id": "${entityId(6)}",
      "dispositions": ["applied"],
      "previous_comparisons": [{"value_pointer": "", "operator": "gte", "operand": 800}],
      "comparisons": [{"value_pointer": "", "operator": "lt", "operand": 800}]
    },
    {
      "id": "rise-moderate", "kind": "observation", "entity_id": "${entityId(6)}",
      "dispositions": ["applied"],
      "previous_comparisons": [{"value_pointer": "", "operator": "lt", "operand": 800}],
      "comparisons": [
        {"value_pointer": "", "operator": "gte", "operand": 800},
        {"value_pointer": "", "operator": "lt", "operand": 1500}
      ]
    },
    {
      "id": "fall-moderate", "kind": "observation", "entity_id": "${entityId(6)}",
      "dispositions": ["applied"],
      "previous_comparisons": [{"value_pointer": "", "operator": "gte", "operand": 1500}],
      "comparisons": [
        {"value_pointer": "", "operator": "gte", "operand": 800},
        {"value_pointer": "", "operator": "lt", "operand": 1500}
      ]
    },
    {
      "id": "rise-high", "kind": "observation", "entity_id": "${entityId(6)}",
      "dispositions": ["applied"],
      "previous_comparisons": [{"value_pointer": "", "operator": "lt", "operand": 1500}],
      "comparisons": [{"value_pointer": "", "operator": "gte", "operand": 1500}]
    }
  ],
  "steps": [{
    "id": "choose-color", "kind": "choose",
    "branches": [
      {
        "id": "green",
        "conditions": {"id": "is-green", "kind": "trigger", "trigger_ids": ["clear"]},
        "steps": [{
          "id": "set-green", "kind": "command", "entity_id": "${entityId(2)}",
          "operation": "set", "parameters": {"value": true, "rgb": [0, 255, 0]}
        }]
      },
      {
        "id": "amber",
        "conditions": {"id": "is-amber", "kind": "trigger", "trigger_ids": ["rise-moderate", "fall-moderate"]},
        "steps": [{
          "id": "set-amber", "kind": "command", "entity_id": "${entityId(2)}",
          "operation": "set", "parameters": {"value": true, "rgb": [255, 191, 0]}
        }]
      },
      {
        "id": "red",
        "conditions": {"id": "is-red", "kind": "trigger", "trigger_ids": ["rise-high"]},
        "steps": [{
          "id": "set-red", "kind": "command", "entity_id": "${entityId(2)}",
          "operation": "set", "parameters": {"value": true, "rgb": [255, 0, 0]}
        }]
      }
    ]
  }]
}`);

const sensor = fixtureEntity(6);
const officeFixture = coreFixture({
  entities: [
    {
      ...sensor,
      name: "CO2 (Office Air Quality)",
      support: { state: { unit: "ppm" }, operations: {} },
      quantities: { "": { unit: "ppm", label: "ppm", fraction_digits: 0 } },
      state: sensor.state && { ...sensor.state, value: 850 },
    },
    { ...fixtureEntity(2), name: "Office RGB light" },
  ],
});

const choiceLabels = (canvas: HTMLElement) =>
  canvas.querySelectorAll<HTMLElement>('[data-slot="flow-choice-label"]');

const keywordSelector = '[data-slot="flow-choice-keyword"]';

const tops = (range: Range) =>
  [...range.getClientRects()]
    .filter((rect) => rect.width > 0)
    .map((rect) => rect.top);

// The alternatives wrap, so compare only the text lines adjacent to the pill.
const orLineGaps = (label: HTMLElement) => {
  const or = within(label).getByText("or", { selector: keywordSelector });
  const before = label.ownerDocument.createRange();
  before.selectNodeContents(label);
  const after = before.cloneRange();
  before.setEndBefore(or);
  after.setStartAfter(or);
  const { top } = or.getBoundingClientRect();
  return [top - Math.max(...tops(before)), Math.min(...tops(after)) - top];
};

export const OfficeCO2Light: Story = {
  name: "Office CO2 light",
  args: { document: office, mode: "view" },
  parameters: officeFixture,
  play: async ({ canvasElement }) => {
    await placed(canvasElement);
    const [, middle] = choiceLabels(canvasElement);
    const moderate =
      "CO2 (Office Air Quality) reports a change to the whole State · value ≥ 800 ppm and value < 1500 ppm · previously value";
    await waitFor(() =>
      expect(middle.textContent).toBe(
        `started by ${moderate} < 800 ppm or ${moderate} ≥ 1500 ppm`
      )
    );
    const labelStyle = getComputedStyle(middle);
    const styles = (keyword: string) =>
      within(middle)
        .getAllByText(keyword, { selector: keywordSelector })
        .map((element) => getComputedStyle(element));
    const operators = [...styles("and"), ...styles("or")];
    const qualifiers = [...styles("started by"), ...styles("previously")];
    await waitFor(() => {
      for (const style of [...operators, ...qualifiers]) {
        expect(style.textTransform).toBe("uppercase");
        expect(Number(style.fontWeight)).toBeGreaterThanOrEqual(600);
      }
      for (const style of operators) {
        expect(style.backgroundColor).not.toBe("rgba(0, 0, 0, 0)");
      }
      for (const style of qualifiers) {
        expect(style.color).not.toBe(labelStyle.color);
      }
    });
    const [device] = within(middle).getAllByText("CO2 (Office Air Quality)");
    await expect(getComputedStyle(device).fontWeight).toBe("500");

    // React Flow scales the canvas, while computed line-height is unscaled.
    const zoom = middle.getBoundingClientRect().width / middle.offsetWidth;
    const lineHeight = Number(labelStyle.lineHeight.replace("px", "")) * zoom;
    const [above, below] = orLineGaps(middle);
    await expect(Math.abs(above - lineHeight)).toBeLessThan(1);
    await expect(Math.abs(below - lineHeight)).toBeLessThan(1);
  },
};

export const NestedTriggerAlternatives: Story = {
  args: {
    mode: "view",
    document: readAutomationDocument(`{
      "name": "Turn off the office light",
      "enabled": true,
      "triggers": [
        {"id": "morning", "kind": "cron", "expression": "0 8 * * *"},
        {"id": "evening", "kind": "cron", "expression": "0 20 * * *"}
      ],
      "steps": [{
        "id": "choose", "kind": "choose",
        "branches": [{
          "id": "lit",
          "conditions": {
            "id": "both", "kind": "all",
            "children": [
              {"id": "on", "kind": "entity_state", "entity_id": "${entityId(2)}", "value_pointer": "", "operator": "eq", "operand": true},
              {"id": "either", "kind": "trigger", "trigger_ids": ["morning", "evening"]}
            ]
          },
          "steps": [{
            "id": "off", "kind": "command", "entity_id": "${entityId(2)}",
            "operation": "set", "parameters": {"value": false}
          }]
        }]
      }]
    }`),
  },
  parameters: officeFixture,
  play: async ({ canvasElement }) => {
    await placed(canvasElement);
    const [label] = choiceLabels(canvasElement);
    await waitFor(() =>
      expect(label).toHaveTextContent("Office RGB light is on and (started by")
    );
    const gaps = orLineGaps(label);
    await expect(Math.max(...gaps.map(Math.abs))).toBeLessThan(1);
  },
};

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
  args: { document: goodnightDocument, onFocusTarget: fn() },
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
    await expect(args.onFocusTarget).toHaveBeenCalledWith(
      "branch:heating/freezing"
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
    await clickChoice(canvasElement, "Condition type", "All");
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
    const state = await clickChoice(canvasElement, "State", /^Unlocked$/iu);
    await expect(state).toHaveTextContent(/^Unlocked$/iu);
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

const contact = (id: number, device: number, name: string) =>
  fixtureEntity(1, {
    id: entityId(id),
    device_id: deviceId(device),
    name,
    adapter_name: name,
    support: { state: { binary_kind: "contact" }, operations: {} },
  });

const doorDevice = (id: number, name: string) => ({
  id: deviceId(id),
  kind: "device" as const,
  name,
  adapter_name: name,
  name_override: null,
});

const pantry = readAutomationDocument(`{
  "name": "Light the pantry while the door is open",
  "enabled": true,
  "triggers": [
    {
      "id": "open-801", "kind": "observation", "entity_id": "${entityId(801)}",
      "dispositions": ["applied"],
      "previous_comparisons": [{"value_pointer": "", "operator": "eq", "operand": false}],
      "comparisons": [{"value_pointer": "", "operator": "eq", "operand": true}]
    },
    {
      "id": "closed", "kind": "sequence",
      "stages": [{
        "entity_id": "${entityId(801)}", "for_seconds": 1,
        "comparisons": [{"value_pointer": "", "operator": "eq", "operand": false}]
      }]
    }
  ],
  "steps": [{
    "id": "check-door", "kind": "if",
    "conditions": {"id": "is-opening", "kind": "trigger", "trigger_ids": ["open-801"]},
    "then": [{
      "id": "light-on", "kind": "command", "entity_id": "${entityId(2)}",
      "operation": "set", "parameters": {"value": true}
    }],
    "else": [{
      "id": "light-off", "kind": "command", "entity_id": "${entityId(2)}",
      "operation": "set", "parameters": {"value": false}
    }]
  }]
}`);
const pantryDefinition = structuredClone(pantry.definition);

export const PantryDoor: Story = {
  args: { document: pantry, mode: "view" },
  parameters: coreFixture({
    entities: [
      contact(801, 801, "Contact"),
      fixtureEntity(2, { name: "Pantry light" }),
    ],
    extraDevices: [doorDevice(801, "Kitchen Pantry Door")],
  }),
  play: async ({ args, canvasElement }) => {
    await placed(canvasElement);
    await waitFor(() => {
      expect(
        node(canvasElement, "#start/trigger/open-801")
      ).toHaveAccessibleName("When: Kitchen Pantry Door, Opens");
      expect(node(canvasElement, "#start/trigger/closed")).toHaveAccessibleName(
        "When: Kitchen Pantry Door, Stays closed for 1 second"
      );
      expect(node(canvasElement, "check-door")).toHaveTextContent(
        "Started by: Kitchen Pantry Door opening"
      );
    });
    await expect(args.document.definition).toEqual(pantryDefinition);
  },
};

const windows = readAutomationDocument(`{
  "name": "Report which window opened",
  "enabled": true,
  "triggers": [
    {
      "id": "open-811", "kind": "observation", "entity_id": "${entityId(811)}",
      "dispositions": ["applied"],
      "previous_comparisons": [{"value_pointer": "", "operator": "eq", "operand": false}],
      "comparisons": [{"value_pointer": "", "operator": "eq", "operand": true}]
    },
    {
      "id": "open-812", "kind": "observation", "entity_id": "${entityId(812)}",
      "dispositions": ["applied"],
      "previous_comparisons": [{"value_pointer": "", "operator": "eq", "operand": false}],
      "comparisons": [{"value_pointer": "", "operator": "eq", "operand": true}]
    },
    {
      "id": "open-813", "kind": "observation", "entity_id": "${entityId(813)}",
      "dispositions": ["applied"],
      "previous_comparisons": [{"value_pointer": "", "operator": "eq", "operand": false}],
      "comparisons": [{"value_pointer": "", "operator": "eq", "operand": true}]
    }
  ],
  "steps": [{
    "id": "which-window", "kind": "choose",
    "branches": [
      {
        "id": "kitchen", "conditions": {
          "id": "either-pane", "kind": "trigger", "trigger_ids": ["open-811", "open-812"]
        },
        "steps": [{
          "id": "kitchen-alert", "kind": "notification", "destination_id": "${destinationId}",
          "title": "Kitchen", "message": "A kitchen window opened."
        }]
      },
      {
        "id": "office", "conditions": {
          "id": "office-pane", "kind": "trigger", "trigger_ids": ["open-813"]
        },
        "steps": [{
          "id": "office-alert", "kind": "notification", "destination_id": "${destinationId}",
          "title": "Office", "message": "The office window opened."
        }]
      }
    ]
  }]
}`);
const windowsDefinition = structuredClone(windows.definition);

export const WindowChannels: Story = {
  args: { document: windows, mode: "view" },
  parameters: coreFixture({
    entities: [
      contact(811, 811, "Kitchen left"),
      contact(812, 811, "Kitchen right"),
      contact(813, 813, "Office"),
    ],
    extraDevices: [doorDevice(811, "Window"), doorDevice(813, "Window")],
  }),
  play: async ({ args, canvasElement }) => {
    await placed(canvasElement);
    await waitFor(() => {
      const [kitchen, officeWindow] = choiceLabels(canvasElement);
      expect(kitchen.textContent).toBe(
        "Started by: Window (Kitchen left) opening or Window (Kitchen right) opening"
      );
      expect(officeWindow.textContent).toBe(
        "Started by: Window (Office) opening"
      );
      for (const [id, channel] of [
        [811, "Kitchen left"],
        [812, "Kitchen right"],
        [813, "Office"],
      ] as const) {
        const card = node(canvasElement, `#start/trigger/open-${id}`);
        expect(card).toHaveTextContent("Window");
        expect(card).toHaveTextContent(channel);
        expect(card).toHaveTextContent("Opens");
      }
    });
    await expect(args.document.definition).toEqual(windowsDefinition);
  },
};
