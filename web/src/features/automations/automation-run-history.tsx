import { ChevronDownIcon } from "lucide-react";
import { useId, useState } from "react";
import type { ReactNode } from "react";

import type {
  ActivityFilter,
  ActivityPage,
  AutomationHistorySummary,
} from "../../api/types";
import { Button } from "../../components/button";
import { Notice } from "../../components/notice";
import { TimelineEarlierButton } from "../../components/timeline";
import { useZonedNow } from "../../lib/local-day";
import { cn } from "../../lib/utils";
import {
  deviceTimeNote,
  useHouseholdTime,
} from "../household/household-settings";
import { ActivityMenu, filterNames } from "./activity-menu";
import { ActivityRow } from "./activity-row";
import {
  collapseOrdinary,
  historyDays,
  historyRowWords,
  spanText,
  usualStart,
} from "./history-wording";

const copy = {
  empty: "Hasn't run yet",
  refreshFailed: "Couldn't refresh history. Showing the last results.",
  loadFailed: "Couldn't load this Automation's history.",
  loadMoreFailed: "Couldn't load earlier runs.",
} as const;

const RetryNotice = ({
  message,
  onRetry,
  className,
}: {
  message: string;
  onRetry?: () => void;
  className: string;
}) => (
  <Notice role="alert" className={className}>
    <p className="m-0">{message}</p>
    <Button
      variant="outline"
      className="max-tablet:h-11 mt-2"
      onClick={() => onRetry?.()}
    >
      Try again
    </Button>
  </Notice>
);

const SuccessGroup = ({
  holdsSelected,
  count,
  span,
  renderRows,
}: {
  holdsSelected: boolean;
  count: number;
  span: string;
  renderRows: () => ReactNode;
}) => {
  const [open, setOpen] = useState(holdsSelected);
  // A link or neighboring Run can reveal the group. Only the disclosure closes it.
  if (holdsSelected && !open) {
    setOpen(true);
  }
  return (
    <>
      <li data-slot="history-more">
        <Button
          aria-expanded={open}
          disabled={holdsSelected}
          className="group text-caption text-muted-foreground max-tablet:min-h-11 h-auto min-h-9 w-full flex-wrap justify-start gap-x-2 gap-y-0 px-2 py-1 text-left font-normal whitespace-normal"
          variant="ghost"
          onClick={() => setOpen(!open)}
        >
          <ChevronDownIcon
            aria-hidden="true"
            className="size-3.5 group-aria-expanded:rotate-180"
          />
          <span>{count} more successes</span>
          <span>{span}</span>
        </Button>
      </li>
      {open && renderRows()}
    </>
  );
};

const ActivityDays = ({
  summaries,
  selectedId,
  onSelect,
  entityLabels,
  zone,
  now,
  dayLevel,
}: Pick<
  AutomationRunHistoryProps,
  "summaries" | "selectedId" | "onSelect" | "entityLabels"
> & {
  zone: string | undefined;
  now: Date;
  dayLevel: 3 | 4 | 5;
}) => {
  const usual = usualStart(summaries);
  const rows = summaries.map((summary) => ({
    summary,
    id: summary.id,
    recorded_at: summary.recorded_at,
    words: historyRowWords(summary, usual),
  }));
  const DayHeading = `h${dayLevel}` as const;
  return historyDays(rows, now, zone).map((day) => {
    const renderRow = (row: (typeof rows)[number]) => (
      <ActivityRow
        key={row.id}
        summary={row.summary}
        words={row.words}
        day={day.label}
        zone={zone}
        entityLabels={entityLabels}
        selected={row.id === selectedId}
        onPress={() => onSelect(row.id === selectedId ? null : row.id)}
      />
    );
    return (
      <div key={day.key}>
        <DayHeading
          data-slot="timeline-heading"
          className="text-caption text-muted-foreground m-0 flex items-center gap-2 pt-2 pb-0.5 font-medium"
        >
          {day.label}
          <span className="bg-gray-5/45 h-px grow" />
        </DayHeading>
        <ul className="m-0 list-none p-0">
          {collapseOrdinary(day.items, (row) => row.words.ordinary).map(
            (line) => {
              if (line.type === "row") {
                return renderRow(line.item);
              }
              return (
                <SuccessGroup
                  key={line.id}
                  holdsSelected={line.items.some(
                    (row) => row.id === selectedId
                  )}
                  count={line.items.length}
                  span={spanText(line.items, zone)}
                  renderRows={() => line.items.map(renderRow)}
                />
              );
            }
          )}
        </ul>
      </div>
    );
  });
};

const noMatches = {
  problems: "No problems.",
  completed: "No completed runs.",
  skipped: "No skipped runs.",
  running: "No runs in progress.",
};

const Placeholder = () => (
  <ul
    aria-label="Loading history"
    aria-busy="true"
    className="m-0 list-none p-0"
  >
    {[0, 1, 2, 3, 4, 5].map((index) => (
      <li
        key={index}
        data-slot="history-placeholder"
        className="grid h-[53px] grid-cols-[1fr_auto] items-center gap-x-2 py-2 ps-8 pe-2"
      >
        <span className="bg-gray-3 h-3.5 w-14 rounded-xs" />
        <span className="bg-gray-3 h-3 w-14 rounded-xs" />
        <span className="bg-gray-3 h-3 w-28 rounded-xs" />
      </li>
    ))}
  </ul>
);

const Paging = ({
  hasMore,
  onLoadMore,
  loadingMore,
  loadMoreFailed,
}: Pick<
  AutomationRunHistoryProps,
  "hasMore" | "onLoadMore" | "loadingMore" | "loadMoreFailed"
>) => {
  if (!hasMore) {
    return null;
  }
  if (loadMoreFailed && !loadingMore) {
    return (
      <RetryNotice
        className="mb-0"
        message={copy.loadMoreFailed}
        onRetry={onLoadMore}
      />
    );
  }
  return (
    // As Feed's Show earlier changes, without a count: later pages are unknown.
    <TimelineEarlierButton
      disabled={loadingMore}
      aria-busy={loadingMore || undefined}
      onClick={() => onLoadMore?.()}
    >
      {loadingMore ? "Loading earlier runs…" : "Show earlier runs"}
    </TimelineEarlierButton>
  );
};

/** Until the household's zone is known, rows wait rather than show the wrong time. */
const heldStatus = (
  zone: "loading" | "ready" | "fallback",
  first: "loading" | "failed" | "ready"
) => (zone === "loading" && first === "ready" ? "loading" : first);

export interface AutomationRunHistoryProps {
  /** Loaded history summaries, newest first. */
  summaries: readonly AutomationHistorySummary[];
  /** The entry drawn on the graph, or null for the plan. */
  selectedId: string | null;
  onSelect: (id: string | null) => void;
  /** The first page: loading, failed, or ready. */
  status: "loading" | "failed" | "ready";
  /** Retries a failed initial load or refresh. */
  onRetry?: () => void;
  /** Whether earlier pages exist. */
  hasMore?: boolean;
  onLoadMore?: () => void;
  loadingMore?: boolean;
  /** The last earlier page failed to load. */
  loadMoreFailed?: boolean;
  filter: ActivityFilter;
  counts: ActivityPage["counts"];
  onFilterChange: (filter: ActivityFilter) => void;
  refreshFailed?: boolean;
  /** Entity names the host already has, for a start worth naming. */
  entityLabels?: ReadonlyMap<string, string>;
  /** The level of the list's own heading; day headings sit one below. */
  headingLevel?: 2 | 3 | 4;
  /** A control beside the heading, such as the host's close button. */
  headerAction?: ReactNode;
  className?: string;
}

/**
 * An Automation's retained Runs and Skips, newest first and grouped by local
 * day. Selecting a row asks the host to draw that entry on the graph; pressing
 * it again clears it. The host loads pages and the selected
 * entry's detail: summaries carry no Steps.
 */
export const AutomationRunHistory = ({
  summaries,
  selectedId,
  filter,
  counts,
  onFilterChange,
  refreshFailed,
  onSelect,
  status: firstStatus,
  onRetry,
  hasMore = false,
  onLoadMore,
  loadingMore = false,
  loadMoreFailed = false,
  entityLabels,
  headingLevel = 2,
  headerAction,
  className,
}: AutomationRunHistoryProps) => {
  const headingId = useId();
  const household = useHouseholdTime();
  const { zone } = household;
  const now = new Date(useZonedNow(zone));
  const status = heldStatus(household.status, firstStatus);
  const Heading = `h${headingLevel}` as const;
  const dayLevel = (headingLevel + 1) as 3 | 4 | 5;
  const ready = status === "ready";
  return (
    <section
      aria-labelledby={headingId}
      data-slot="automation-run-history"
      className={cn("@container min-w-0", className)}
    >
      <div className="max-tablet:min-h-11 flex min-h-9 flex-wrap items-center gap-1">
        <Heading id={headingId} className="text-body m-0 me-auto font-semibold">
          History
          {filter !== "all" && (
            <span className="text-violet-text ms-1 inline-block font-medium">
              · {filterNames[filter]}
            </span>
          )}
        </Heading>
        <ActivityMenu
          filter={filter}
          counts={counts}
          onFilterChange={onFilterChange}
        />
        {headerAction}
      </div>
      {household.status === "fallback" && ready && (
        <p
          data-slot="history-zone-note"
          className="text-caption text-muted-foreground m-0 mb-2"
        >
          {deviceTimeNote}
        </p>
      )}
      {status === "loading" && <Placeholder />}
      {status === "failed" && (
        <RetryNotice
          className="mt-0"
          message={copy.loadFailed}
          onRetry={onRetry}
        />
      )}
      {ready && refreshFailed && (
        <RetryNotice
          className="mt-2"
          message={copy.refreshFailed}
          onRetry={onRetry}
        />
      )}
      {ready && summaries.length === 0 && filter === "all" && (
        <div data-slot="history-empty" className="text-label mt-3">
          <p className="m-0 font-medium">{copy.empty}</p>
          <p className="text-muted-foreground m-0 mt-1">
            Each time it runs, or its Only if check stops it, the time and what
            happened show here.
          </p>
        </div>
      )}
      {ready && summaries.length === 0 && filter !== "all" && (
        <p
          data-slot="history-no-matches"
          className="text-label text-muted-foreground m-0 py-6 text-center"
        >
          {noMatches[filter]}
        </p>
      )}
      {ready && (
        <>
          <ActivityDays
            key={filter}
            summaries={summaries}
            selectedId={selectedId}
            onSelect={onSelect}
            entityLabels={entityLabels}
            zone={zone}
            now={now}
            dayLevel={dayLevel}
          />
          <Paging
            hasMore={hasMore}
            onLoadMore={onLoadMore}
            loadingMore={loadingMore}
            loadMoreFailed={loadMoreFailed}
          />
        </>
      )}
    </section>
  );
};
