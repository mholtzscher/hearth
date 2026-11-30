import { useId, useState } from "react";
import type { ReactNode } from "react";

import type { AutomationHistorySummary } from "../../api/types";
import { Button } from "../../components/button";
import { usePhoneLayout } from "../../components/details-surface";
import { Notice } from "../../components/notice";
import { SegmentedControl } from "../../components/segmented-control";
import {
  Timeline,
  TimelineEarlierButton,
  TimelineEntry,
  TimelineGroup,
  timelineColumns,
} from "../../components/timeline";
import { useZonedNow } from "../../lib/local-day";
import { cn } from "../../lib/utils";
import {
  deviceTimeNote,
  useHouseholdTime,
} from "../household/household-settings";
import {
  collapseOrdinary,
  historyDays,
  historyRowWords,
  spanText,
  usualStart,
} from "./history-wording";
import type { HistoryRowWords } from "./history-wording";
import { clockTime } from "./plain-run-wording";
import type { RunTone } from "./plain-run-wording";
import { SwapWord } from "./swap-word";

type Filter = "all" | "problems";

const copy = {
  empty: "Hasn't run yet",
  loadFailed: "Couldn't load this Automation's history.",
  loadMoreFailed: "Couldn't load earlier runs.",
} as const;

const toneWords: Record<RunTone, string> = {
  ok: "text-gray-9",
  info: "text-gray-9",
  // A plain success stays quiet, so a column of them reads calm.
  neutral: "text-muted-foreground",
  warn: "text-warning",
  error: "text-destructive",
};
/** The status tone dot's color, as the timeline marker takes it. */
const toneColor: Record<RunTone, string> = {
  ok: "var(--color-success)",
  info: "var(--color-info)",
  neutral: "var(--color-gray-7)",
  warn: "var(--color-warning)",
  error: "var(--color-destructive)",
};

/** Phone targets are 44px. */
const touchHeight = "max-tablet:h-11";

interface Row {
  summary: AutomationHistorySummary;
  words: HistoryRowWords;
}

/** One history row: a press target on the shared timeline, without its rail. */
const HistoryRow = ({
  row,
  day,
  zone,
  selected,
  loading,
  onPress,
}: {
  row: Row;
  day: string;
  zone: string | undefined;
  selected: boolean;
  /** The selected entry's detail is still loading: its dot breathes. */
  loading: boolean;
  onPress: () => void;
}) => {
  const { summary, words } = row;
  return (
    <TimelineEntry
      attributes={{
        "data-entry-id": summary.id,
        "data-tone": words.tone,
      }}
      time={{
        dateTime: summary.recorded_at,
        text: clockTime(summary.recorded_at, zone),
        // The day heading is outside the button; the name carries it too.
        prefix: day,
      }}
      color={toneColor[words.tone]}
      marker="status"
      // A rail would run through the selected row's surface.
      rail={false}
      pending={words.pending || (selected && loading)}
      press={{ pressed: selected, onPress }}
    >
      <span className="[overflow-wrap:anywhere]">
        <span className={toneWords[words.tone]}>{words.outcome}</span>
        {words.code && (
          <>
            {" "}
            <code className="text-muted-foreground font-mono">
              {words.code}
            </code>
          </>
        )}
        {words.note && (
          <span className="text-muted-foreground"> · {words.note}</span>
        )}
      </span>
    </TimelineEntry>
  );
};

/** A run of plain successes folded to one line that expands in place. */
const MoreLine = ({
  rows,
  zone,
  open,
  canCollapse,
  onToggle,
}: {
  rows: readonly Row[];
  zone: string | undefined;
  open: boolean;
  /** False while the run holds the selected entry, which stays in view. */
  canCollapse: boolean;
  onToggle: () => void;
}) => {
  const words = `${rows.length} more ${rows.length === 1 ? "run" : "runs"}`;
  return (
    <div
      data-slot="history-more"
      className={cn(timelineColumns, "text-label items-center py-1 ps-3 pe-1")}
    >
      <span className="text-muted-foreground col-start-3 flex min-w-0 items-center justify-between gap-2">
        <span>
          {words}
          <span className="text-caption block">
            {spanText(
              rows.map((row) => row.summary),
              zone
            )}
          </span>
        </span>
        {(canCollapse || !open) && (
          <Button
            variant="outline"
            className={touchHeight}
            aria-expanded={open}
            aria-label={`${open ? "Collapse" : "Expand"}: ${words}`}
            onClick={onToggle}
          >
            <SwapWord
              word={open ? "Collapse" : "Expand"}
              other={open ? "Expand" : "Collapse"}
            />
          </Button>
        )}
      </span>
    </div>
  );
};

/** Placeholder rows at a ready row's height, in the timeline's columns; they do not move. */
const Placeholder = () => (
  <ul
    aria-label="Loading history"
    aria-busy="true"
    className="m-0 grid list-none gap-0.5 p-0"
  >
    {[0, 1, 2, 3, 4, 5].map((index) => (
      <li
        key={index}
        data-slot="history-placeholder"
        className={cn(
          timelineColumns,
          "tablet:pointer-fine:min-h-9 tablet:pointer-fine:py-2 min-h-11 items-center px-3 py-3"
        )}
      >
        <span className="bg-gray-3 h-3.5 w-14 justify-self-end rounded-xs" />
        <span />
        <span className="bg-gray-3 h-3.5 w-28 rounded-xs" />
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
      <Notice role="alert" className="mb-0">
        <p className="m-0">{copy.loadMoreFailed}</p>
        <Button
          variant="outline"
          className={cn(touchHeight, "mt-2")}
          onClick={() => onLoadMore?.()}
        >
          Try again
        </Button>
      </Notice>
    );
  }
  return (
    // As Feed's Show earlier changes, without a count: later pages are unknown.
    <TimelineEarlierButton
      inset
      disabled={loadingMore}
      aria-busy={loadingMore || undefined}
      onClick={() => onLoadMore?.()}
    >
      {loadingMore ? "Loading earlier runs…" : "Show earlier runs"}
    </TimelineEarlierButton>
  );
};

/** How many loaded entries History lists as problems, for the page's History button. */
export const problemCount = (
  summaries: readonly AutomationHistorySummary[]
): number => {
  const usual = usualStart(summaries);
  return summaries.filter(
    (summary) => historyRowWords(summary, usual ? { usual } : {}).problem
  ).length;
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
  /** Loads the first page again after it failed. */
  onRetry?: () => void;
  /** Whether earlier pages exist. */
  hasMore?: boolean;
  onLoadMore?: () => void;
  loadingMore?: boolean;
  /** The last earlier page failed to load. */
  loadMoreFailed?: boolean;
  /** The selected entry's detail is loading; its row shows Pending. */
  selectedLoading?: boolean;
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
  selectedLoading = false,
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
  const [filter, setFilter] = useState<Filter>("all");
  const phone = usePhoneLayout();
  const [expanded, setExpanded] = useState<ReadonlySet<string>>(new Set());
  const household = useHouseholdTime();
  const { zone } = household;
  const now = new Date(useZonedNow(zone));
  const status = heldStatus(household.status, firstStatus);
  const Heading = `h${headingLevel}` as const;
  const dayLevel = (headingLevel + 1) as 3 | 4 | 5;
  const usual = usualStart(summaries);
  const rows: Row[] = summaries.map((summary) => ({
    summary,
    words: historyRowWords(summary, {
      ...(usual ? { usual } : {}),
      entityLabel: (id) => entityLabels?.get(id),
    }),
  }));
  const problems = rows.filter((row) => row.words.problem);
  const shown = filter === "problems" ? problems : rows;
  const toggle = (id: string) => {
    const next = new Set(expanded);
    if (next.has(id)) {
      next.delete(id);
    } else {
      next.add(id);
    }
    setExpanded(next);
  };
  const ready = status === "ready";
  return (
    <section
      aria-labelledby={headingId}
      data-slot="automation-run-history"
      // Show earlier lines up with the words only where there is room, as in Feed.
      className={cn("@container min-w-0", className)}
    >
      <div className="max-tablet:min-h-11 mb-3 flex min-h-8 items-center justify-between gap-3">
        <Heading id={headingId} className="text-body m-0 font-semibold">
          History
        </Heading>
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
        <Notice role="alert" className="mt-0">
          <p className="m-0">{copy.loadFailed}</p>
          <Button
            variant="outline"
            className={cn(touchHeight, "mt-2")}
            onClick={() => onRetry?.()}
          >
            Try again
          </Button>
        </Notice>
      )}
      {ready && rows.length === 0 && (
        <div data-slot="history-empty" className="text-label">
          <p className="m-0 font-medium">{copy.empty}</p>
          <p className="text-muted-foreground m-0 mt-1">
            Each time it runs, or its Only if check stops it, the time and what
            happened show here.
          </p>
        </div>
      )}
      {ready && rows.length > 0 && (
        <>
          <div className="mb-2 w-fit">
            <SegmentedControl
              label="Show"
              value={filter}
              onValueChange={setFilter}
              size={phone ? "touch" : "default"}
              options={[
                { value: "all", label: "All" },
                {
                  value: "problems",
                  // A count over loaded pages would look complete; show it only when it is.
                  label: hasMore ? "Problems" : `Problems ${problems.length}`,
                },
              ]}
            />
          </div>
          {shown.length === 0 && (
            <p
              data-slot="history-no-matches"
              className="text-label text-muted-foreground m-0 py-2.5"
            >
              {hasMore ? "No problems in what's loaded." : "No problems."}
            </p>
          )}
          <Timeline>
            {historyDays(
              shown.map((row) => ({
                ...row,
                recorded_at: row.summary.recorded_at,
                id: row.summary.id,
              })),
              now,
              zone
            ).map((day) => (
              <TimelineGroup
                key={day.key}
                heading={day.label}
                headingLevel={dayLevel}
                inset
              >
                {collapseOrdinary(
                  day.items,
                  (row) => row.words.ordinary
                ).flatMap((line) => {
                  if (line.type === "row") {
                    return [
                      <HistoryRow
                        key={line.item.id}
                        row={line.item}
                        day={day.label}
                        zone={zone}
                        selected={line.item.id === selectedId}
                        loading={selectedLoading}
                        onPress={() =>
                          onSelect(
                            line.item.id === selectedId ? null : line.item.id
                          )
                        }
                      />,
                    ];
                  }
                  // The selected entry is never hidden: its run stays expanded.
                  const holdsSelected = line.items.some(
                    (item) => item.id === selectedId
                  );
                  const open = holdsSelected || expanded.has(line.id);
                  return [
                    <li key={line.id}>
                      <MoreLine
                        rows={line.items}
                        zone={zone}
                        open={open}
                        canCollapse={!holdsSelected}
                        onToggle={() => toggle(line.id)}
                      />
                    </li>,
                    ...(open
                      ? line.items.map((item) => (
                          <HistoryRow
                            key={item.id}
                            row={item}
                            day={day.label}
                            zone={zone}
                            selected={item.id === selectedId}
                            loading={selectedLoading}
                            onPress={() =>
                              onSelect(item.id === selectedId ? null : item.id)
                            }
                          />
                        ))
                      : []),
                  ];
                })}
              </TimelineGroup>
            ))}
            <Paging
              hasMore={hasMore}
              onLoadMore={onLoadMore}
              loadingMore={loadingMore}
              loadMoreFailed={loadMoreFailed}
            />
          </Timeline>
        </>
      )}
    </section>
  );
};
