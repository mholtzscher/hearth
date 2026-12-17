import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, fn, userEvent, waitFor, within } from "storybook/test";

import {
  goodnightDocument,
  hallwayDocument,
} from "../../../../.storybook/automation-graph-fixtures";
import { entityId } from "../../../../.storybook/fixtures";
import { coreFixture } from "../../../../.storybook/msw-handlers";
import { readAutomationDocument } from "../document";
import { AutomationFlow } from "./automation-flow";
import { clickChoice, flowMeta, node, placed } from "./flow-story-helpers";

const meta = {
  title: "Components/Automations/Flow/Commands",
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

/** The Device list names each Entity with its Device, since names repeat. */
export const DeviceNamesInTheList: Story = {
  name: "Device names in the list",
  play: async ({ canvas, canvasElement }) => {
    await placed(canvasElement);
    await userEvent.click(node(canvasElement, "lamp-on"));
    const device = await canvas.findByRole("combobox", { name: "Device" });
    await waitFor(() =>
      expect(device).toHaveTextContent(/^Hallway lamp \(Lamp power\)$/u)
    );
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
      await list.findByRole("option", {
        name: "Kitchen switch (Kitchen light)",
      })
    ).toBeVisible();
    await expect(
      list.queryByRole("option", { name: /Illuminance/u })
    ).toBeNull();
    await userEvent.keyboard("{Escape}");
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
      await canvas.findByRole("option", {
        name: "Hallway lamp (Lamp brightness)",
      })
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

export const ChangeOperation: Story = {
  parameters: targets,
  args: { document: climate, onValidityChange: fn() },
  play: async ({ args, canvas, canvasElement, userEvent: user }) => {
    await placed(canvasElement);
    await user.click(node(canvasElement, "heat"));
    const operation = await clickChoice(
      canvasElement,
      "Operation",
      "set target"
    );
    await expect(operation).toHaveTextContent("set target");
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
      await canvas.findByRole("option", {
        name: "Living room purifier (Fan level)",
      })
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
