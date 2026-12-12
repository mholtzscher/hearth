import { useRef } from "react";
import type { KeyboardEvent } from "react";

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

interface FactRowViewProps {
  row: FactRow;
  index: number;
  selected: boolean;
  selectedIndex: number;
  enrichmentFor: (entityId: string) => EntityEnrichment | null;
  onSelect: (factId: string) => void;
  onKeyDown: (
    event: KeyboardEvent<HTMLTableRowElement>,
    factId: string,
    index: number
  ) => void;
}

const FactRowView = ({
  row,
  index,
  selected,
  selectedIndex,
  enrichmentFor,
  onSelect,
  onKeyDown,
}: FactRowViewProps) => {
  const { fact } = row;
  const enrichment = enrichmentFor(fact.entityId);
  const isGridEntry =
    selectedIndex === -1 ? index === 0 : index === selectedIndex;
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
    <TableRow
      data-fact-id={fact.id}
      tabIndex={isGridEntry ? 0 : -1}
      aria-selected={selected}
      data-state={selected ? "selected" : undefined}
      className={cn(
        "focus-visible:outline-ring cursor-pointer align-top focus-visible:outline-2",
        row.fromLive && "border-s-success border-s-2"
      )}
      onClick={() => onSelect(fact.id)}
      onKeyDown={(event) => onKeyDown(event, fact.id, index)}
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
    </TableRow>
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
}: FactsTableProps) => {
  const selectedIndex = display.findIndex((row) => row.fact.id === selectedId);
  const tableViewportRef = useRef<HTMLDivElement | null>(null);

  const onRowKeyDown = (
    event: KeyboardEvent<HTMLTableRowElement>,
    factId: string,
    index: number
  ) => {
    const domRows =
      tableViewportRef.current?.querySelectorAll<HTMLTableRowElement>(
        "tr[data-fact-id]"
      );
    const count = domRows?.length ?? 0;
    if (count === 0) {
      return;
    }
    let next = -1;
    switch (event.key) {
      case "ArrowDown": {
        next = Math.min(count - 1, index + 1);
        break;
      }
      case "ArrowUp": {
        next = Math.max(0, index - 1);
        break;
      }
      case "Home": {
        next = 0;
        break;
      }
      case "End": {
        next = count - 1;
        break;
      }
      case "PageDown": {
        next = Math.min(count - 1, index + 10);
        break;
      }
      case "PageUp": {
        next = Math.max(0, index - 10);
        break;
      }
      case "Enter":
      case " ": {
        event.preventDefault();
        onSelect(factId);
        return;
      }
      default: {
        return;
      }
    }
    event.preventDefault();
    const target = domRows?.[next];
    const targetId = target?.dataset.factId ?? null;
    if (targetId) {
      onSelect(targetId);
    }
    target?.focus();
    target?.scrollIntoView({ block: "nearest" });
  };

  return (
    <div className="mt-2" ref={tableViewportRef}>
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
              selected={row.fact.id === selectedId}
              selectedIndex={selectedIndex}
              enrichmentFor={enrichmentFor}
              onSelect={onSelect}
              onKeyDown={onRowKeyDown}
            />
          ))}
        </TableBody>
      </Table>
    </div>
  );
};
