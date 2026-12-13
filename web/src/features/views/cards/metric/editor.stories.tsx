import type { Meta, StoryObj } from "@storybook/react-vite";
import type { ComponentProps } from "react";
import { expect, fn } from "storybook/test";

import { entityId } from "../../../../../.storybook/fixtures";
import { editorGrid, useEditorDraft } from "../editor-story-helpers";
import { MetricEditor } from "./editor";

const Draft = (args: ComponentProps<typeof MetricEditor>) => (
  <MetricEditor {...args} {...useEditorDraft(args)} />
);

const meta = {
  title: "Components/Editors/MetricEditor",
  component: MetricEditor,
  tags: ["ai-generated"],
  decorators: [editorGrid],
  args: {
    value: {
      label: "Outdoor humidity",
      trend: "24h",
      range: true,
      source: {
        kind: "entity-state",
        entity_id: entityId(102),
        entity_type: "hearth.relativehumidity/v1",
      },
    },
    onChange: fn(),
  },
  render: (args) => <Draft {...args} />,
  parameters: {
    docs: {
      description: {
        component:
          "The Metric card's fields in the dashboard editor. It reports each edit to the owning draft and keeps no state.",
      },
    },
  },
} satisfies Meta<typeof MetricEditor>;
export default meta;
type Story = StoryObj<typeof meta>;

export const RemoveTrend: Story = {
  play: async ({ canvas, userEvent, args }) => {
    await userEvent.click(canvas.getByRole("combobox", { name: "Trend" }));
    await userEvent.click(
      await canvas.findByRole("option", { name: "No trend" })
    );
    await expect(args.onChange).toHaveBeenLastCalledWith(
      expect.objectContaining({ trend: undefined })
    );
    await expect(
      canvas.getByRole("combobox", { name: "Trend" })
    ).toHaveTextContent("No trend");
  },
};
export const HideRange: Story = {
  play: async ({ canvas, userEvent, args }) => {
    const range = canvas.getByRole("checkbox", { name: "Show range" });
    await expect(range).toBeChecked();
    await userEvent.click(range);
    await expect(range).not.toBeChecked();
    await expect(args.onChange).toHaveBeenLastCalledWith(
      expect.objectContaining({ range: undefined })
    );
  },
};
export const LabelTooLong: Story = {
  args: { value: { ...meta.args.value, label: "x".repeat(121) } },
  play: async ({ canvas }) => {
    await expect(
      canvas.getByRole("textbox", { name: "Label" })
    ).toHaveAttribute("aria-invalid", "true");
    await expect(
      canvas.getByText("Use at most 120 characters for the label.")
    ).toBeVisible();
  },
};
