import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, fn, userEvent, waitFor, within } from "storybook/test";

import {
  goodnightDocument,
  hallwayDocument,
} from "../../../../.storybook/automation-graph-fixtures";
import {
  goodnightGarage,
  hallwaySkipped,
} from "../../../../.storybook/automation-run-fixtures";
import { entityId } from "../../../../.storybook/fixtures";
import { readAutomationDocument } from "../document";
import { AutomationFlow } from "./automation-flow";
import { flowMeta, node, placed } from "./flow-story-helpers";

const meta = {
  parameters: flowMeta.parameters,
  decorators: flowMeta.decorators,
  beforeEach: flowMeta.beforeEach,
  title: "Components/Automations/Flow/Exact",
  component: AutomationFlow,
  tags: ["ai-generated"],
  args: {
    document: goodnightDocument,
    variant: "panel",
    headingLevel: 2,
    showHeading: true,
  },
} satisfies Meta<typeof AutomationFlow>;
export default meta;
type Story = StoryObj<typeof meta>;

export const RunReading: Story = {
  args: { historyEntry: goodnightGarage },
  play: async ({ canvas, canvasElement, userEvent: user }) => {
    await placed(canvasElement);
    await user.click(node(canvasElement, "garage-position"));
    const panel = await canvas.findByRole("region", {
      name: /^Read state: Read Garage door/u,
    });
    await expect(panel).not.toHaveTextContent("/position");
    await user.click(
      within(panel).getByRole("button", { name: "Technical details" })
    );
    const source = await within(panel).findByText(
      /"value_pointer": "\/position"/u
    );
    await expect(source).toBeVisible();
    await expect(source.tagName).toBe("PRE");
    await expect(
      panel.textContent?.replace(source.textContent ?? "", "")
    ).not.toContain("/position");
    await expect(
      within(panel).getByRole("link", { name: /Garage door/u })
    ).toHaveAttribute("href", `/entities/${entityId(706)}`);
  },
};

export const UnreachedAction: Story = {
  args: {
    document: hallwayDocument,
    historyEntry: hallwaySkipped,
    documentRevision: 3,
  },
  play: async ({ canvas, canvasElement, userEvent: user }) => {
    await placed(canvasElement);
    await user.click(node(canvasElement, "lamp-on"));
    const panel = within(
      await canvas.findByRole("region", { name: /^Action: Turn on/u })
    );
    await user.click(panel.getByRole("button", { name: "Technical details" }));
    await expect(
      panel.getByRole("link", { name: /Lamp power/u })
    ).toHaveAttribute("href", `/entities/${entityId(14)}`);
  },
};

export const StartAndAdmissionLinks: Story = {
  play: async ({ canvas, canvasElement, userEvent: user }) => {
    await placed(canvasElement);
    await user.click(
      await canvas.findByRole("article", { name: /^When: Bedside button/u })
    );
    await user.click(
      await canvas.findByRole("button", { name: "Technical details" })
    );
    await expect(
      await canvas.findByRole("link", { name: /Button/u })
    ).toHaveAttribute("href", `/entities/${entityId(704)}`);
    await user.click(canvas.getByRole("button", { name: "Close" }));
    await user.click(node(canvasElement, "#admission"));
    await user.click(
      await canvas.findByRole("button", { name: "Technical details" })
    );
    await expect(
      await canvas.findByRole("link", { name: /Away mode/u })
    ).toHaveAttribute("href", `/entities/${entityId(713)}`);
  },
};

const dataSteps =
  readAutomationDocument(`{"name":"Read the garage","enabled":false,"triggers":[],"variables":{"exact":9007199254740993},"steps":[
{"id":"door","kind":"read_state","entity_id":"${entityId(706)}","value_pointer":"/position","on_unusable":"null"},
{"id":"remember","kind":"set_variables","assignments":{"counter":9007199254740993},"assignments_expr":{"open":"steps.door.output > 0"}},
{"id":"forecast","kind":"function","adapter_id":"weather","function_key":"hourly","contract_fingerprint":"sha256-v1:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","arguments":{"hours":1}},
{"id":"later","kind":"function","adapter_id":"weather","function_key":"hourly","contract_fingerprint":"sha256-v1:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","arguments_expr":"{hours: vars.counter}"}
]}`);

const fill = async (field: HTMLElement, text: string) => {
  await userEvent.clear(field);
  if (text) {
    await userEvent.paste(text);
  }
  await userEvent.tab();
};

export const ReadState: Story = {
  args: {
    document: dataSteps,
    mode: "edit",
    onChange: fn(),
    onValidityChange: fn(),
  },
  play: async ({ canvas, canvasElement, args }) => {
    await placed(canvasElement);
    await userEvent.click(node(canvasElement, "door"));
    await waitFor(() =>
      expect(
        canvas.getByRole("combobox", { name: "Reading" })
      ).toHaveTextContent("Position")
    );
    await expect(
      canvas.getByRole("combobox", { name: "Device" })
    ).toHaveTextContent(/Garage door/u);
    const age = canvas.getByLabelText(/Maximum age/u);
    await fill(age, "0");
    await waitFor(() =>
      expect(args.onValidityChange).toHaveBeenLastCalledWith(false)
    );
    await fill(age, "300");
    await waitFor(() =>
      expect(args.onChange).toHaveBeenLastCalledWith(
        expect.objectContaining({
          source: dataSteps.source.replace(
            '"on_unusable":"null"',
            '"on_unusable":"null","max_age_seconds":300'
          ),
        })
      )
    );
    await fill(canvas.getByLabelText(/Maximum age/u), "");
    await waitFor(() =>
      expect(args.onChange).toHaveBeenLastCalledWith(dataSteps)
    );
  },
};

export const SetVariables: Story = {
  args: {
    document: dataSteps,
    mode: "edit",
    onChange: fn(),
    onValidityChange: fn(),
  },
  play: async ({ canvas, canvasElement, args }) => {
    await placed(canvasElement);
    await userEvent.click(node(canvasElement, "remember"));
    const name = await canvas.findByDisplayValue("counter");
    await fill(name, "open");
    await expect(name).toHaveAttribute("aria-invalid", "true");
    await fill(name, "count");
    await waitFor(() =>
      expect(args.onChange).toHaveBeenLastCalledWith(
        expect.objectContaining({
          source: dataSteps.source.replace('"counter":', '"count":'),
        })
      )
    );
    const value = canvas.getByLabelText("Value (JSON)");
    await fill(value, "[");
    await waitFor(() =>
      expect(args.onValidityChange).toHaveBeenLastCalledWith(false)
    );
    await fill(value, "false");
    await fill(canvas.getByLabelText("Expression"), "vars.exact > 1");
    await userEvent.click(canvas.getByRole("button", { name: "Add value" }));
    await userEvent.click(
      await canvas.findByRole("button", { name: "Remove variable value_1" })
    );
    await waitFor(() =>
      expect(args.onChange).toHaveBeenLastCalledWith(
        expect.objectContaining({
          source: dataSteps.source
            .replace('"counter":9007199254740993', '"count":false')
            .replace("steps.door.output > 0", "vars.exact > 1"),
        })
      )
    );
  },
};

export const FunctionArguments: Story = {
  args: {
    document: dataSteps,
    mode: "edit",
    onChange: fn(),
    onValidityChange: fn(),
  },
  play: async ({ canvas, canvasElement, args }) => {
    await placed(canvasElement);
    await userEvent.click(node(canvasElement, "forecast"));
    const field = await canvas.findByLabelText("Arguments (JSON object)");
    await fill(field, "[]");
    await waitFor(() =>
      expect(args.onValidityChange).toHaveBeenLastCalledWith(false)
    );
    await fill(field, '{"hours":12}');
    await waitFor(() =>
      expect(args.onChange).toHaveBeenLastCalledWith(
        expect.objectContaining({
          source: dataSteps.source.replace('"hours":1', '"hours":12'),
        })
      )
    );
  },
};

export const FunctionExpression: Story = {
  args: {
    document: dataSteps,
    mode: "edit",
    onChange: fn(),
    onValidityChange: fn(),
  },
  play: async ({ canvas, canvasElement, args }) => {
    await placed(canvasElement);
    await userEvent.click(node(canvasElement, "later"));
    const field = await canvas.findByLabelText("Arguments expression");
    await fill(field, "");
    await waitFor(() =>
      expect(args.onValidityChange).toHaveBeenLastCalledWith(false)
    );
    await fill(field, "{hours: 6}");
    await waitFor(() =>
      expect(args.onChange).toHaveBeenLastCalledWith(
        expect.objectContaining({
          source: dataSteps.source.replace("hours: vars.counter", "hours: 6"),
        })
      )
    );
  },
};
