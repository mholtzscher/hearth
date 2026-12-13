"use client";

import { createGridFocus, definePrimitive } from "@ui-sdk/core";
import type { GridCell } from "@ui-sdk/core";
import { createParts } from "@ui-sdk/react/primitive";

import type {
  EntityEventFactData,
  ObservationFactData,
} from "../../api/device-facts.ts";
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
import { cn } from "../../lib/utils.ts";
import type { StatusTone } from "./fact-formatting.ts";
import {
  clockTime,
  deltaLabel,
  compactJson,
  renderObservationValue,
  sourceTimeOf,
  familyTone,
} from "./fact-formatting.ts";
import type { EntityEnrichment, FactRow } from "./fact-rows.ts";
import type { SnapshotState } from "./use-fact-snapshot.ts";

const originLabel = (row: FactRow): string => {
  if (row.fromSnapshot && row.fromLive) {
    return "snapshot + live";
  }
  return row.fromLive ? "live" : "snapshot";
};

const originTone = (row: FactRow): StatusTone =>
  row.fromLive ? "success" : "default";

const dispositionTone = (data: ObservationFactData): StatusTone =>
  data.disposition === "applied" ? "success" : "default";

const emptyFactsMessage = (
  rowsLength: number,
  snapshotState: SnapshotState
): string => {
  if (rowsLength > 0) {
    return "No facts match the current filters.";
  }
  if (snapshotState === "reading") {
    return "Reading the retained snapshot…";
  }
  return "No facts in view. Refresh the snapshot or enable live streaming.";
};

export const FactSummary = ({
  displayCount,
  filteredCount,
  rowCount,
  duplicateCount,
  malformedCount,
}: {
  displayCount: number;
  filteredCount: number;
  rowCount: number;
  duplicateCount: number;
  malformedCount: number;
}) => (
  <div className="text-muted-foreground text-label mt-2 flex flex-wrap items-baseline gap-x-3">
    <span id="device-facts-summary">
      Newest first · showing {displayCount} of {filteredCount} matching ·{" "}
      {rowCount} in view (snapshot ∪ live)
    </span>
    {duplicateCount > 0 && (
      <span
        className="text-warning"
        title="The same fct_ id arrived from both consumers; rows are keyed by fact id."
      >
        {duplicateCount} duplicate fct_ id collapsed
      </span>
    )}
    {malformedCount > 0 && (
      <span className="text-warning">
        {malformedCount} malformed message(s) skipped in the last snapshot
      </span>
    )}
  </div>
);

type GridOptions = Pick<FactsTableProps, "display" | "selectedId" | "onSelect">;

const gridState = ({
  display,
  selectedId,
}: GridOptions): { active: GridCell | null } => {
  const row = display.findIndex(({ fact }) => fact.id === selectedId);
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
          select(target.fact.id);
        }
      },
    });
    return {
      grid,
      select,
      items: () =>
        rows().map(({ fact }) => ({ value: fact.id, label: fact.id })),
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
  const enrichment = enrichmentFor(fact.entityId);
  const value =
    fact.family === "observation"
      ? renderObservationValue(
          (fact.data as ObservationFactData).value,
          enrichment?.type,
          enrichment?.unit
        )
      : "—";
  const source = sourceTimeOf(fact);
  const valueTitle =
    fact.family === "observation"
      ? compactJson((fact.data as ObservationFactData).value)
      : "Entity Events carry no value";
  return (
    <GridRow
      render={<TableRow />}
      row={index}
      col={0}
      value={fact.id}
      className={cn(
        "focus-visible:outline-ring cursor-pointer align-top focus-visible:outline-2",
        row.fromLive && "border-s-success border-s-2"
      )}
    >
      <TableCell>
        <StatusChip status={fact.family} tone={familyTone(fact.family)} />
      </TableCell>
      <TableCell>
        {fact.family === "observation" ? (
          <StatusChip
            status={(fact.data as ObservationFactData).disposition}
            tone={dispositionTone(fact.data as ObservationFactData)}
          />
        ) : (
          <span className="font-medium">
            {(fact.data as EntityEventFactData).name}
          </span>
        )}
      </TableCell>
      <TableCell className="whitespace-normal">
        <span className="block truncate" title={fact.entityId}>
          {enrichment?.name ?? "(unresolved entity)"}
        </span>
        <span className="text-muted-foreground text-label block truncate">
          {enrichment?.deviceName || fact.entityId}
        </span>
      </TableCell>
      <TableCell className="whitespace-normal">
        <span className="block max-w-[12rem] truncate" title={valueTitle}>
          {value}
        </span>
      </TableCell>
      <TableCell>
        <div className="flex flex-wrap items-center gap-1">
          <StatusChip status={originLabel(row)} tone={originTone(row)} />
          {fact.warnings.length > 0 && (
            <span title={fact.warnings.join("\n")}>
              <StatusChip
                status={`${fact.warnings.length} mismatch`}
                tone="warning"
              />
            </span>
          )}
        </div>
      </TableCell>
      <TableCell className="max-w-[13rem]">
        <span
          className="text-muted-foreground text-label block truncate font-mono"
          title={fact.id}
        >
          {fact.id}
        </span>
      </TableCell>
      <TableCell className="text-muted-foreground text-label font-mono">
        <span title={fact.envelope.emitted_at}>
          {clockTime(fact.envelope.emitted_at)}
        </span>
      </TableCell>
      <TableCell className="text-muted-foreground text-label font-mono">
        <span title={source}>{clockTime(source)}</span>
        <span className="ms-1">
          {deltaLabel(source, fact.envelope.emitted_at)}
        </span>
      </TableCell>
    </GridRow>
  );
};

interface FactsTableProps {
  display: FactRow[];
  rowsLength: number;
  selectedId: string | null;
  snapshotState: SnapshotState;
  enrichmentFor: (entityId: string) => EntityEnrichment | null;
  onSelect: (factId: string) => void;
}

export const FactsTable = ({
  display,
  rowsLength,
  selectedId,
  snapshotState,
  enrichmentFor,
  onSelect,
}: FactsTableProps) => (
  <FactGrid
    className="mt-2"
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
          <TableHead className="w-[7.5rem]">Origin</TableHead>
          <TableHead className="w-[13rem]">Fact id</TableHead>
          <TableHead className="w-[7.5rem]">Emitted (UTC)</TableHead>
          <TableHead className="w-[7.5rem]">Source (UTC)</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {display.length === 0 && (
          <EmptyRow
            colSpan={8}
            message={emptyFactsMessage(rowsLength, snapshotState)}
          />
        )}
        {display.map((row, index) => (
          <FactRowView
            key={row.fact.id}
            row={row}
            index={index}
            enrichmentFor={enrichmentFor}
          />
        ))}
      </TableBody>
    </Table>
  </FactGrid>
);
