import type {
  AutomationHistoryEntry,
  AutomationHistorySummary,
  Collection,
} from "../../../api/types.ts";
import { Button } from "../../../components/button.tsx";
import { Card } from "../../../components/card.tsx";
import { EmptyRow } from "../../../components/empty-row.tsx";
import { ErrorBox } from "../../../components/error-box.tsx";
import { Section } from "../../../components/section.tsx";
import { StatusChip } from "../../../components/status-chip.tsx";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "../../../components/table.tsx";
import { assertNever } from "../definition-tree";
import { AutomationRunView } from "./run-view";
import { AutomationSkipView } from "./skip-view";

const historySummaryStatus = (summary: AutomationHistorySummary): string => {
  switch (summary.kind) {
    case "run": {
      return summary.status;
    }
    case "skip": {
      return summary.reason;
    }
    default: {
      return assertNever(summary);
    }
  }
};

/** One retained history entry: exactly one of Run or Skip is present. */
const AutomationHistoryEntryView = ({
  entry,
  labels,
}: {
  entry: AutomationHistoryEntry;
  labels: ReadonlyMap<string, string>;
}) => {
  switch (entry.kind) {
    case "run": {
      return <AutomationRunView run={entry.run} labels={labels} />;
    }
    case "skip": {
      return <AutomationSkipView skip={entry.skip} labels={labels} />;
    }
    default: {
      return assertNever(entry);
    }
  }
};

export const AutomationHistorySection = ({
  entry,
  entryError,
  entryLoading,
  history,
  historyError,
  historyLoading,
  labels,
  onNextPage,
  onRefresh,
  onSelectEntry,
  selectedEntryId,
  showHistory,
}: {
  entry: AutomationHistoryEntry | null;
  entryError: Error | null;
  entryLoading: boolean;
  history: Collection<AutomationHistorySummary> | null;
  historyError: Error | null;
  historyLoading: boolean;
  labels: ReadonlyMap<string, string>;
  onNextPage: (cursor: string) => void;
  onRefresh: () => void;
  onSelectEntry: (entryId: string) => void;
  selectedEntryId: string | undefined;
  showHistory: boolean;
}) => {
  if (!showHistory) {
    return null;
  }
  return (
    <Section title="History">
      <div className="flex flex-wrap items-center gap-2">
        <Button size="default" variant="outline" onClick={onRefresh}>
          Refresh history
        </Button>
        {historyLoading && (
          <span className="text-muted-foreground text-label">Loading…</span>
        )}
      </div>
      <p className="text-muted-foreground text-label mt-1.5">
        Newest first, Runs and Skips together. Select an entry id to load its
        recorded detail.
      </p>
      {historyError && <ErrorBox error={historyError} />}
      {historyError && history && (
        <output>History not refreshed. Showing the last result.</output>
      )}
      {history && (
        <>
          <Table className="mt-3" aria-label="Automation history">
            <TableHeader>
              <TableRow>
                <TableHead>Kind</TableHead>
                <TableHead>Recorded</TableHead>
                <TableHead>Status / reason</TableHead>
                <TableHead>Revision</TableHead>
                <TableHead>Entry id</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {history.items.length === 0 && (
                <EmptyRow
                  colSpan={5}
                  message="No Runs or Skips recorded yet."
                />
              )}
              {history.items.map((summary) => (
                <TableRow
                  key={summary.id}
                  className={
                    summary.id === selectedEntryId ? "bg-muted/50" : undefined
                  }
                >
                  <TableCell>
                    <StatusChip status={summary.kind} />
                  </TableCell>
                  <TableCell className="text-muted-foreground text-label font-mono">
                    {summary.recorded_at}
                  </TableCell>
                  <TableCell>
                    <StatusChip status={historySummaryStatus(summary)} />
                  </TableCell>
                  <TableCell className="text-label font-mono">
                    {summary.revision}
                  </TableCell>
                  <TableCell className="max-w-[18rem]">
                    <Button
                      variant="link"
                      size="default"
                      className="font-mono"
                      aria-current={
                        summary.id === selectedEntryId ? "true" : undefined
                      }
                      onClick={() => onSelectEntry(summary.id)}
                    >
                      {summary.id}
                    </Button>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
          {history.next_cursor && (
            <Button
              size="default"
              variant="outline"
              className="mt-2"
              onClick={() => {
                const cursor = history.next_cursor;
                if (cursor) {
                  onNextPage(cursor);
                }
              }}
            >
              Next page
            </Button>
          )}
        </>
      )}
      {selectedEntryId && (
        <Card size="compact" className="mt-4">
          {entryLoading && (
            <p className="text-muted-foreground text-label">Loading entry…</p>
          )}
          {entryError && <ErrorBox error={entryError} />}
          {entryError && entry && (
            <output>Entry not refreshed. Showing the last result.</output>
          )}
          {entry && (
            <AutomationHistoryEntryView entry={entry} labels={labels} />
          )}
        </Card>
      )}
    </Section>
  );
};
