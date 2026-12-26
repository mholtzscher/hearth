"use client";

import { createGridFocus, definePrimitive } from "@ui-sdk/core";
import type { GridCell } from "@ui-sdk/core";
import { createParts } from "@ui-sdk/react/primitive";

import { EmptyRow } from "../../components/empty-row.tsx";
import { StatusChip } from "../../components/status-chip.tsx";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "../../components/table.tsx";
import {
  clockTime,
  compactJson,
  renderObservationValue,
} from "./fact-formatting.ts";
import type { EntityEnrichment, FactRow } from "./fact-rows.ts";

export const FactSummary = ({
  displayCount,
  filteredCount,
  rowCount,
}: {
  displayCount: number;
  filteredCount: number;
  rowCount: number;
}) => (
  <div className="text-muted-foreground text-label mt-2 flex flex-wrap items-baseline gap-x-3">
    <span id="device-facts-summary">
      Newest first · showing {displayCount} of {filteredCount} matching ·{" "}
      {rowCount} in view
    </span>
  </div>
);

type GridOptions = Pick<FactsTableProps, "display" | "selectedId" | "onSelect">;

const gridState = ({
  display,
  selectedId,
}: GridOptions): { active: GridCell | null } => {
  const row = display.findIndex(({ id }) => id === selectedId);
  return { active: row === -1 ? null : { row, col: 0 } };
};

const factGrid = definePrimitive({
  name: "fact-grid",
  options: { display: "value", selectedId: "value", onSelect: "callback" },
  state: gridState,
  sync: gridState,
  api: (context) => {
    const rows = () => context.options().display;
    const select = (id: string) => context.options().onSelect(id);
    const grid = createGridFocus(context, {
      key: "active",
      rows: () => rows().length,
      cols: () => 1,
      onMove: ({ row }) => {
        const target = rows()[row];
        if (target) {
          select(target.id);
        }
      },
    });
    return {
      grid,
      select,
      items: () =>
        rows().map(({ fact, id }) => ({ value: id, label: fact.report_id })),
      keydown(event: KeyboardEvent, id: string) {
        if (event.key === "Enter" || event.key === " ") {
          event.preventDefault();
          select(id);
          return;
        }
        // SDK Home/End move within a row. Each fact is one focus target.
        if (event.key === "Home" || event.key === "End") {
          event.preventDefault();
          grid.focus(
            { row: event.key === "Home" ? 0 : rows().length - 1, col: 0 },
            {
              reason: "list-navigation",
              event,
            }
          );
          return;
        }
        grid.keydown(event);
      },
    };
  },
  slots: (slot) => ({
    root: slot({ role: "group" }),
    row: slot<GridCell & { value: string }>({
      role: "row",
      focus: "roving",
      props: { row: "number", col: "number", value: "string" },
      attrs: (state, { api, props }) => ({
        tabindex: api.grid.tabIndex(state, props),
        "aria-selected": String(state.active?.row === props.row),
        "data-state": state.active?.row === props.row ? "selected" : undefined,
        "data-fact-id": props.value,
      }),
      press: ({ api, props }) => api.select(props.value),
      on: {
        keydown: (event, { api, props }) => api.keydown(event, props.value),
      },
      bind: (el, { api, props }) => api.grid.bind(el, props),
    }),
  }),
  agent: { actions: ["select"], closed: true, items: (api) => api.items() },
});

const { Root: FactGrid, Row: GridRow } = createParts(factGrid, {
  root: "div",
  row: "tr",
});

interface FactRowViewProps {
  row: FactRow;
  index: number;
  enrichmentFor: (entityId: string) => EntityEnrichment | null;
}

const FactRowView = ({ row, index, enrichmentFor }: FactRowViewProps) => {
  const { fact } = row;
  const enrichment = enrichmentFor(fact.entity_id);
  const value =
    fact.body.kind === "reading"
      ? renderObservationValue(
          fact.body.value,
          enrichment?.type,
          enrichment?.unit
        )
      : "—";
  const valueTitle =
    fact.body.kind === "reading"
      ? compactJson(fact.body.value)
      : "Entity Events carry no value";
  return (
    <GridRow
      render={<TableRow />}
      row={index}
      col={0}
      value={row.id}
      className="focus-visible:outline-ring border-s-success cursor-pointer border-s-2 align-top focus-visible:outline-2"
    >
      <TableCell>
        <StatusChip
          status={fact.body.kind}
          tone={fact.body.kind === "event" ? "info" : "default"}
        />
      </TableCell>
      <TableCell>
        {fact.body.kind === "reading" ? (
          <StatusChip
            status={fact.body.disposition}
            tone={fact.body.disposition === "applied" ? "success" : "default"}
          />
        ) : (
          <span className="font-medium">{fact.body.name}</span>
        )}
      </TableCell>
      <TableCell className="whitespace-normal">
        <span className="block truncate" title={fact.entity_id}>
          {enrichment?.name ?? "(unresolved entity)"}
        </span>
        <span className="text-muted-foreground text-label block truncate">
          {enrichment?.deviceName || fact.entity_id}
        </span>
      </TableCell>
      <TableCell className="whitespace-normal">
        <span className="block max-w-[12rem] truncate" title={valueTitle}>
          {value}
        </span>
      </TableCell>
      <TableCell>
        {row.segment} / {fact.sequence}
      </TableCell>
      <TableCell className="max-w-[13rem]">
        <span
          className="text-muted-foreground text-label block truncate font-mono"
          title={fact.report_id}
        >
          {fact.report_id}
        </span>
      </TableCell>
      <TableCell className="text-muted-foreground text-label font-mono">
        <span title={fact.received_at}>{clockTime(fact.received_at)}</span>
      </TableCell>
    </GridRow>
  );
};

interface FactsTableProps {
  display: FactRow[];
  rowsLength: number;
  selectedId: string | null;
  enrichmentFor: (entityId: string) => EntityEnrichment | null;
  onSelect: (factId: string) => void;
}

export const FactsTable = ({
  display,
  rowsLength,
  selectedId,
  enrichmentFor,
  onSelect,
}: FactsTableProps) => (
  <FactGrid
    className="mt-2 min-w-0 overflow-x-auto"
    aria-label="Fact selection"
    display={display}
    selectedId={selectedId}
    onSelect={onSelect}
  >
    <Table
      role="grid"
      aria-label="Device facts, newest first"
      aria-describedby="device-facts-summary"
    >
      <TableHeader>
        <TableRow>
          <TableHead className="w-[6.5rem]">Family</TableHead>
          <TableHead className="w-[7.5rem]">Outcome / event</TableHead>
          <TableHead>Entity / device</TableHead>
          <TableHead className="w-[12rem]">Value</TableHead>
          <TableHead className="w-[7.5rem]">Segment / seq.</TableHead>
          <TableHead className="w-[13rem]">Report ID</TableHead>
          <TableHead className="w-[7.5rem]">Received (UTC)</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {display.length === 0 && (
          <EmptyRow
            colSpan={7}
            message={
              rowsLength
                ? "No facts match the current filters."
                : "No live facts received yet."
            }
          />
        )}
        {display.map((row, index) => (
          <FactRowView
            key={row.id}
            row={row}
            index={index}
            enrichmentFor={enrichmentFor}
          />
        ))}
      </TableBody>
    </Table>
  </FactGrid>
);
