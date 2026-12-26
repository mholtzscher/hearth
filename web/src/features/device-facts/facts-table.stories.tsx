import type { Meta, StoryObj } from "@storybook/react-vite";
import { useState } from "react";
import type { ComponentProps } from "react";
import { expect, fn } from "storybook/test";

import type { FactRow } from "./fact-rows";
import { FactSummary, FactsTable } from "./facts-table";

const display: FactRow[] = Array.from({ length: 13 }, (_, index) => {
  const sequence = 13 - index;
  const id = String(sequence);
  return {
    id,
    segment: 1,
    fact: {
      sequence,
      report_id: `obs_01912345-6789-7abc-8def-${id.padStart(12, "0")}`,
      entity_id: "ent_01912345-6789-7abc-8def-0123456789ab",
      received_at: new Date(Date.UTC(2026, 0, 1, 10, sequence)).toISOString(),
      body: {
        kind: "reading",
        disposition: "applied",
        value: 20_000 + sequence * 100,
      },
    },
  };
});

const InteractiveFactsTable = (args: ComponentProps<typeof FactsTable>) => {
  const [selectedId, setSelectedId] = useState<string | null>(args.selectedId);
  return (
    <>
      <FactSummary
        displayCount={args.display.length}
        filteredCount={args.display.length}
        rowCount={args.rowsLength}
      />
      <FactsTable
        {...args}
        selectedId={selectedId}
        onSelect={(id) => {
          setSelectedId(id);
          args.onSelect(id);
        }}
      />
    </>
  );
};

const meta = {
  title: "Features/Device Facts/FactsTable",
  component: FactsTable,
  tags: ["ai-generated"],
  args: {
    display,
    rowsLength: 13,
    selectedId: null,
    enrichmentFor: () => ({
      name: "Temperature",
      type: "hearth.temperature/v1",
      deviceId: "dev_weather",
      deviceName: "Weather station",
    }),
    onSelect: fn(),
  },
  render: InteractiveFactsTable,
} satisfies Meta<typeof FactsTable>;
export default meta;
type Story = StoryObj<typeof meta>;

export const RowNavigation: Story = {
  play: async ({ args, canvas, userEvent }) => {
    const rows = canvas.getAllByRole("row").slice(1);
    const first = canvas.getByRole("row", { name: /000000000013/u });
    await expect(rows.filter((row) => row.tabIndex === 0)).toEqual([first]);
    first.focus();
    const move = async (key: string, sequence: number) => {
      await userEvent.keyboard(key);
      const id = String(sequence);
      const selected = canvas.getByRole("row", { selected: true });
      await expect(selected).toHaveTextContent(id.padStart(12, "0"));
      await expect(selected).toHaveFocus();
      await expect(args.onSelect).toHaveBeenLastCalledWith(id);
      await expect(rows.filter((row) => row.tabIndex === 0)).toEqual([
        selected,
      ]);
    };
    await move("{Enter}", 13);
    await move("{ArrowDown}", 12);
    await move("{PageDown}", 2);
    await move("{End}", 1);
    await move("{PageUp}", 11);
    await move("{ArrowUp}", 12);
    await move("{Home}", 13);
    await userEvent.click(canvas.getByText(/000000000008$/u));
    await expect(args.onSelect).toHaveBeenLastCalledWith("8");
    await move(" ", 8);
    await expect(args.onSelect).toHaveBeenCalledTimes(9);
  },
};
