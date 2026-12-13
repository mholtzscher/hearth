import type { Meta, StoryObj } from "@storybook/react-vite";
import { useState } from "react";
import type { ComponentProps } from "react";
import { expect, fn } from "storybook/test";

import type { FactRow } from "./fact-rows";
import { FactSummary, FactsTable } from "./facts-table";

const display: FactRow[] = Array.from({ length: 13 }, (_, index) => {
  const sequence = 13 - index;
  const id = `fct_temperature_${sequence}`;
  const time = new Date(Date.UTC(2026, 0, 1, 10, sequence)).toISOString();
  const data = {
    observation_id: `obs_${sequence}`,
    entity_id: "ent_temperature",
    disposition: "applied" as const,
    value: 20_000 + sequence * 100,
    adapter_received_at: time,
    observed_at: time,
  };
  const envelope = {
    id,
    schema: "urn:hearth:schema:observation-fact:v1",
    emitted_at: time,
    correlation_id: `cor_${sequence}`,
    causation_id: data.observation_id,
    data,
  };
  return {
    fromSnapshot: true,
    fromLive: false,
    fact: {
      id,
      family: "observation" as const,
      variant: "applied",
      subject: `hearth.v1.core.fact.entity.${data.entity_id}.observation.applied`,
      entityId: data.entity_id,
      envelope,
      data,
      rawPayload: envelope,
      streamSequence: sequence,
      brokerStoredAt: time,
      consumer: "snapshot",
      deliveryCount: 1,
      deliveredBy: "snapshot" as const,
      deliveredAt: time,
      headers: { "Nats-Msg-Id": [id] },
      msgIdHeader: id,
      warnings: [],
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
        duplicateCount={0}
        malformedCount={0}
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
    snapshotState: "ready",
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
    const first = canvas.getByRole("row", { name: /fct_temperature_13/u });
    await expect(rows.filter((row) => row.tabIndex === 0)).toEqual([first]);
    first.focus();
    const move = async (key: string, sequence: number) => {
      await userEvent.keyboard(key);
      const id = `fct_temperature_${sequence}`;
      const selected = canvas.getByRole("row", { selected: true });
      await expect(selected).toHaveTextContent(id);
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
    await userEvent.click(canvas.getByText("fct_temperature_8"));
    await expect(args.onSelect).toHaveBeenLastCalledWith("fct_temperature_8");
    await move(" ", 8);
    await expect(args.onSelect).toHaveBeenCalledTimes(9);
  },
};
