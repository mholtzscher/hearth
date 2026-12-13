import type { Meta, StoryObj } from "@storybook/react-vite";
import type { ComponentProps } from "react";
import { expect, fn } from "storybook/test";

import { createEntities, entityId } from "../../../../../.storybook/fixtures";
import { editorGrid, useEditorDraft } from "../editor-story-helpers";
import { RankingEditor } from "./editor";

const Draft = (args: ComponentProps<typeof RankingEditor>) => (
  <RankingEditor {...args} {...useEditorDraft(args)} />
);

const meta = {
  title: "Components/Editors/RankingEditor",
  component: RankingEditor,
  tags: ["ai-generated"],
  decorators: [editorGrid],
  args: {
    value: {
      title: "Room temperatures",
      rows: [
        {
          label: "Outdoor",
          source: {
            kind: "entity-state",
            entity_id: entityId(101),
            entity_type: "hearth.temperature/v1",
          },
        },
        {
          label: "Bedroom",
          source: {
            kind: "entity-state",
            entity_id: entityId(114),
            entity_type: "hearth.temperature/v1",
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
          "The Ranking card's fields in the dashboard editor: its title, optional range window, and two to twelve readings that share one canonical unit.",
      },
    },
  },
} satisfies Meta<typeof RankingEditor>;
export default meta;
type Story = StoryObj<typeof meta>;

export const ChooseRangeWindow: Story = {
  play: async ({ canvas, userEvent, args }) => {
    await userEvent.click(
      canvas.getByRole("combobox", { name: "Show each row's range over" })
    );
    await userEvent.click(
      await canvas.findByRole("option", { name: "Last 7 days" })
    );
    await expect(args.onChange).toHaveBeenLastCalledWith(
      expect.objectContaining({ range: "7d" })
    );
    await userEvent.click(
      canvas.getByRole("combobox", { name: "Show each row's range over" })
    );
    await userEvent.click(
      await canvas.findByRole("option", { name: "Current reading only" })
    );
    await expect(args.onChange).toHaveBeenLastCalledWith(
      expect.objectContaining({ range: undefined })
    );
  },
};
export const AddReading: Story = {
  play: async ({ canvas, userEvent, args }) => {
    await userEvent.click(
      canvas.getByRole("combobox", { name: "Add reading" })
    );
    await userEvent.click(
      await canvas.findByRole("option", { name: "Living room" })
    );
    await expect(args.onChange).toHaveBeenLastCalledWith(
      expect.objectContaining({
        rows: expect.arrayContaining([
          {
            source: expect.objectContaining({ entity_id: entityId(15) }),
          },
        ]),
      })
    );
    await expect(
      await canvas.findByRole("textbox", { name: "Row 3 label" })
    ).toBeVisible();
  },
};
export const OnlyCompatibleReadings: Story = {
  play: async ({ canvas, userEvent }) => {
    await userEvent.click(
      canvas.getByRole("combobox", { name: "Add reading" })
    );
    await expect(
      await canvas.findByRole("option", { name: "Living room" })
    ).toBeVisible();
    // Rain is in millimetres, not milli-Celsius.
    await expect(
      canvas.queryByRole("option", { name: "Rain today" })
    ).toBeNull();
    // Already ranked.
    await expect(
      canvas.queryByRole("option", { name: "Outdoor temperature" })
    ).toBeNull();
    await userEvent.keyboard("{Escape}");
  },
};
export const LabelRow: Story = {
  play: async ({ canvas, userEvent, args }) => {
    const label = canvas.getByRole("textbox", { name: "Row 2 label" });
    await userEvent.clear(label);
    await userEvent.type(label, "Guest room");
    await expect(args.onChange).toHaveBeenLastCalledWith(
      expect.objectContaining({
        rows: [
          expect.objectContaining({ label: "Outdoor" }),
          expect.objectContaining({ label: "Guest room" }),
        ],
      })
    );
  },
};
/** A ranking needs two rows, so the last two cannot be removed. */
export const RemoveRow: Story = {
  args: {
    value: {
      title: "Room temperatures",
      rows: [
        {
          label: "Outdoor",
          source: {
            kind: "entity-state",
            entity_id: entityId(101),
            entity_type: "hearth.temperature/v1",
          },
        },
        {
          label: "Bedroom",
          source: {
            kind: "entity-state",
            entity_id: entityId(114),
            entity_type: "hearth.temperature/v1",
          },
        },
        {
          label: "Living room",
          source: {
            kind: "entity-state",
            entity_id: entityId(15),
            entity_type: "hearth.temperature/v1",
          },
        },
      ],
    },
  },
  play: async ({ canvas, userEvent, args }) => {
    await userEvent.click(canvas.getByRole("button", { name: "Remove row 2" }));
    await expect(args.onChange).toHaveBeenLastCalledWith(
      expect.objectContaining({
        rows: [
          expect.objectContaining({ label: "Outdoor" }),
          expect.objectContaining({ label: "Living room" }),
        ],
      })
    );
    await expect(
      canvas.getByRole("button", { name: "Remove row 1" })
    ).toBeDisabled();
  },
};
export const TitleRequired: Story = {
  args: { value: { ...meta.args.value, title: "" } },
  play: async ({ canvas }) => {
    await expect(
      canvas.getByText("Use 1–120 characters for the ranking title.")
    ).toBeVisible();
  },
};
