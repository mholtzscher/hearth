import type { Meta, StoryObj } from "@storybook/react-vite";
import type { ComponentProps } from "react";
import { expect, fn } from "storybook/test";

import { createEntities, entityId } from "../../../../../.storybook/fixtures";
import { editorGrid, useEditorDraft } from "../editor-story-helpers";
import { TimeSeriesEditor } from "./editor";

const Draft = (args: ComponentProps<typeof TimeSeriesEditor>) => (
  <TimeSeriesEditor {...args} {...useEditorDraft(args)} />
);

const meta = {
  title: "Components/Editors/TimeSeriesEditor",
  component: TimeSeriesEditor,
  tags: ["ai-generated"],
  decorators: [editorGrid],
  args: {
    value: {
      title: "Temperatures",
      series: [
        {
          label: "Outdoor",
          source: {
            kind: "entity-series",
            entity_id: entityId(101),
            entity_type: "hearth.temperature/v1",
            window: "24h",
          },
        },
        {
          label: "Bedroom",
          source: {
            kind: "entity-series",
            entity_id: entityId(114),
            entity_type: "hearth.temperature/v1",
            window: "24h",
          },
        },
      ],
    },
    choices: createEntities(),
    onChange: fn(),
  },
  render: (args) => <Draft {...args} />,
  parameters: {
    docs: {
      description: {
        component:
          "The TimeSeries card's fields in the dashboard editor. Every series shares one window, and only sensors with the chart's unit can be added.",
      },
    },
  },
} satisfies Meta<typeof TimeSeriesEditor>;
export default meta;
type Story = StoryObj<typeof meta>;

export const ChangeWindow: Story = {
  play: async ({ canvas, userEvent, args }) => {
    await userEvent.click(
      canvas.getByRole("combobox", { name: "Time window" })
    );
    await expect(
      await canvas.findByRole("option", {
        name: "Today against the last 7 days",
      })
    ).toHaveAttribute("aria-disabled", "true");
    await userEvent.click(
      await canvas.findByRole("option", { name: "Last 7 days" })
    );
    await expect(args.onChange).toHaveBeenLastCalledWith(
      expect.objectContaining({
        series: [
          expect.objectContaining({
            source: expect.objectContaining({ window: "7d" }),
          }),
          expect.objectContaining({
            source: expect.objectContaining({ window: "7d" }),
          }),
        ],
      })
    );
  },
};
export const AddSensor: Story = {
  play: async ({ canvas, userEvent, args }) => {
    await userEvent.click(canvas.getByRole("combobox", { name: "Add sensor" }));
    await userEvent.click(
      await canvas.findByRole("option", { name: "Living room" })
    );
    await expect(args.onChange).toHaveBeenLastCalledWith(
      expect.objectContaining({
        series: expect.arrayContaining([
          {
            source: expect.objectContaining({
              entity_id: entityId(15),
              window: "24h",
            }),
          },
        ]),
      })
    );
    await expect(
      await canvas.findByRole("textbox", { name: "Series 3 label" })
    ).toBeVisible();
  },
};
export const RemoveSeries: Story = {
  play: async ({ canvas, userEvent, args }) => {
    await userEvent.click(
      canvas.getByRole("button", { name: "Remove series 2" })
    );
    await expect(args.onChange).toHaveBeenLastCalledWith(
      expect.objectContaining({
        series: [expect.objectContaining({ label: "Outdoor" })],
      })
    );
  },
};
export const TitleRequired: Story = {
  args: { value: { ...meta.args.value, title: "" } },
  play: async ({ canvas }) => {
    await expect(
      canvas.getByText("Use 1–120 characters for the chart title.")
    ).toBeVisible();
  },
};
/** Series with different fields each keep their own field; changing one leaves the other. */
export const MixedFields: Story = {
  args: {
    value: {
      title: "Hallway thermostat",
      series: [
        {
          label: "Heat to",
          source: {
            kind: "entity-series",
            entity_id: entityId(501),
            entity_type: "hearth.thermostat/v1",
            field: "/target_temperature_low",
            window: "24h",
          },
        },
        {
          label: "Room",
          source: {
            kind: "entity-series",
            entity_id: entityId(501),
            entity_type: "hearth.thermostat/v1",
            field: "/current_temperature",
            window: "24h",
          },
        },
      ],
    },
  },
  play: async ({ args, canvas, userEvent }) => {
    const fields = canvas.getAllByRole("combobox", { name: "State field" });
    await expect(fields).toHaveLength(2);
    await userEvent.click(fields[0]);
    await userEvent.click(
      await canvas.findByRole("option", { name: "/target_temperature_high" })
    );
    await expect(args.onChange).toHaveBeenLastCalledWith(
      expect.objectContaining({
        series: [
          expect.objectContaining({
            source: expect.objectContaining({
              field: "/target_temperature_high",
            }),
          }),
          expect.objectContaining({
            source: expect.objectContaining({ field: "/current_temperature" }),
          }),
        ],
      })
    );
  },
};
