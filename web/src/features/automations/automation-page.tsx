import { useEffect, useMemo, useRef, useState } from "react";
import {
  Link,
  useNavigate,
  useParams,
  useSearchParams,
} from "react-router-dom";

import {
  automationFetch,
  automationJsonSource,
} from "../../api/automation-json";
import { deleteAutomation, getAutomation } from "../../api/automations";
import { ApiError, useBaseUrlVersion } from "../../api/client";
import { useApi } from "../../api/hooks";
import { problemCode } from "../../api/problem";
import type {
  Automation,
  AutomationHistoryEntry,
  AutomationHistorySummary,
  Collection,
} from "../../api/types";
import { Button } from "../../components/button";
import { DecisionDialog } from "../../components/decision-dialog";
import { usePhoneLayout } from "../../components/details-surface";
import { Notice, StatusNotice } from "../../components/notice";
import { PageHeader } from "../../components/page-header";
import { SegmentedControl } from "../../components/segmented-control";
import { Switch } from "../../components/switch";
import { cn } from "../../lib/utils";
import { StatusDot } from "../views/controls/status-dot";
import { useOptionalWorkspace } from "../workspace/workspace";
import {
  automationHistoryPath,
  automationReferenceIds,
  blockedSkipId,
  manualRunProblem,
  replaceEnablement,
  startManualRun,
  useAutomationHistoryEntry,
  useAutomationHistoryPage,
  useEntityLabels,
} from "./automation-requests";
import { AutomationRunHistory } from "./automation-run-history";
import { LazyAutomationFlow } from "./flow/lazy-automation-flow";
import { anyRunning, mergeHistoryRows } from "./history-rows";
import { automationsPath, developmentAutomationPath } from "./paths";
import type { RunTone } from "./plain-run-wording";

/**
 * How often a running Run is reread while it is on screen. A Command settles
 * in seconds and a Wait lasts minutes, so 5 seconds keeps the drawn Run close
 * to live at 12 small requests a minute, and only while something runs.
 */
const RUNNING_POLL_MS = 5000;

/** The page's container, as the Dashboards library lays out a page. */
const pageFrame =
  "max-tablet:px-5 max-tablet:pt-4 mx-auto max-w-[1440px] px-7 pt-[22px] pb-10";

const isNotFound = (error: Error | null) =>
  (error instanceof ApiError && error.status === 404) ||
  problemCode(error) === "not_found";

/** One reserved line of feedback for the header's actions. */
interface ActionLine {
  tone: RunTone;
  words: string;
  pending?: boolean;
}

const lineWords: Record<RunTone, string> = {
  ok: "text-muted-foreground",
  info: "text-muted-foreground",
  neutral: "text-muted-foreground",
  warn: "text-warning",
  error: "text-destructive",
};

/** The household words for a manual Run that created no Run, or may have. */
const runNowLine = (error: unknown): ActionLine => {
  switch (manualRunProblem(error)) {
    case "busy": {
      return {
        tone: "warn",
        words: "It's already running, so no new Run started.",
      };
    }
    case "admission_unavailable": {
      return {
        tone: "warn",
        words: "Hearth isn't starting Runs right now, so none started.",
      };
    }
    case "not_found": {
      return { tone: "error", words: "This Automation no longer exists." };
    }
    case "conditions_false": {
      return {
        tone: "neutral",
        words: "Didn't run: the Only if check said no.",
      };
    }
    case "conditions_unknown": {
      return {
        tone: "warn",
        words: "Didn't run: the Only if check couldn't be answered.",
      };
    }
    case "conditions_blocked": {
      return {
        tone: "warn",
        words: "Didn't run: the Only if check stopped it.",
      };
    }
    default: {
      // The POST is not idempotent: an unclear failure may still have started a Run.
      return {
        tone: "warn",
        words: "It may have started. Check History before running it again.",
      };
    }
  }
};

/** Loaded history: the first page, reread while a Run runs, and earlier pages appended. */
const useRunHistory = (automationId: string, polling: boolean) => {
  const first = useAutomationHistoryPage({
    automationId,
    cursor: undefined,
    nonce: 0,
    intervalMs: polling ? RUNNING_POLL_MS : null,
  });
  const [earlier, setEarlier] = useState<{
    items: AutomationHistorySummary[];
    cursor: string | null | undefined;
    loading: boolean;
    failed: boolean;
  }>({ items: [], cursor: undefined, loading: false, failed: false });
  const cursor =
    earlier.cursor === undefined ? first.data?.next_cursor : earlier.cursor;
  const loadEarlier = async () => {
    if (!cursor || earlier.loading) {
      return;
    }
    setEarlier((current) => ({ ...current, loading: true, failed: false }));
    try {
      const page = await automationFetch<Collection<AutomationHistorySummary>>(
        automationHistoryPath(automationId, cursor)
      );
      setEarlier((current) => ({
        items: [...current.items, ...page.items],
        cursor: page.next_cursor ?? null,
        loading: false,
        failed: false,
      }));
    } catch {
      setEarlier((current) => ({ ...current, loading: false, failed: true }));
    }
  };
  // Rows earlier first-page reads showed: a reread first page drops its last
  // rows when new entries arrive, and the earlier pages start past them.
  const [shown, setShown] = useState<{
    page: Collection<AutomationHistorySummary> | null;
    rows: AutomationHistorySummary[];
  }>({ page: null, rows: [] });
  if (first.data && first.data !== shown.page) {
    setShown({
      page: first.data,
      rows: mergeHistoryRows(first.data.items, shown.rows, []),
    });
  }
  const summaries = mergeHistoryRows(
    first.data?.items ?? [],
    shown.rows,
    earlier.items
  );
  let status: "loading" | "failed" | "ready" = "ready";
  if (!first.data) {
    status = first.error ? "failed" : "loading";
  }
  return {
    summaries,
    status,
    hasMore: Boolean(cursor),
    loadingEarlier: earlier.loading,
    earlierFailed: earlier.failed,
    loadEarlier,
    refresh: first.refresh,
  };
};

const entryRunning = (entry: AutomationHistoryEntry | null) =>
  entry?.kind === "run" && entry.run.status === "running";

/**
 * The Entities the page names. A definition this version cannot read
 * contributes none rather than stopping the page.
 */
const referenceIds = (
  automation: Automation | null,
  entry: AutomationHistoryEntry | null,
  summaries: readonly AutomationHistorySummary[]
): string[] => {
  try {
    return automationReferenceIds(
      automation?.definition,
      entry,
      null,
      summaries
    );
  } catch {
    return automationReferenceIds(undefined, null, null, summaries);
  }
};

/** The exact source the flow reads, when this response kept it. */
const graphDocument = (automation: Automation) => {
  let source: string | undefined;
  try {
    source = automationJsonSource(automation.definition);
  } catch {
    // The page says it cannot draw this one and points to Development.
  }
  return source === undefined
    ? undefined
    : { source, definition: automation.definition };
};

const AutomationHeader = ({
  automation,
  line,
  toggling,
  requested,
  runStarting,
  onToggle,
  onRunNow,
  onAsk,
  onRemove,
  developmentHref,
}: {
  automation: Automation;
  line: ActionLine | undefined;
  toggling: boolean;
  /** The state asked for while the change is pending. */
  requested: boolean | undefined;
  runStarting: boolean;
  onToggle: (enabled: boolean) => void;
  onRunNow: () => void;
  onAsk: (() => void) | undefined;
  onRemove: () => void;
  developmentHref: string;
}) => {
  const enabled = requested ?? automation.definition.enabled;
  return (
    <PageHeader
      title={automation.definition.name}
      description={
        <div className="flex flex-wrap items-center justify-between gap-x-4">
          <Link
            className="text-link max-tablet:min-h-11 inline-flex min-h-7 items-center"
            to={developmentHref}
          >
            Open in Development
          </Link>
          <p
            data-slot="automation-action-line"
            // Reserved whether or not an action has something to say.
            className="m-0 flex min-h-[21px] items-center gap-1.5"
            aria-live="polite"
          >
            {line && (
              <>
                <StatusDot tone={line.tone} pending={line.pending} />
                <span className={lineWords[line.tone]}>{line.words}</span>
              </>
            )}
          </p>
        </div>
      }
    >
      <label className="text-label flex min-h-11 items-center gap-2 pe-2">
        <Switch
          size="touch"
          checked={enabled}
          disabled={toggling}
          aria-label="Automatic Runs"
          onCheckedChange={onToggle}
        />
        <span>
          {enabled ? "On" : "Off"}
          {!enabled && (
            <span className="text-muted-foreground"> · runs only by hand</span>
          )}
        </span>
      </label>
      <Button
        variant="outline"
        size="touch"
        disabled={runStarting}
        onClick={onRunNow}
      >
        Run now
      </Button>
      {onAsk && (
        <Button variant="outline" size="touch" onClick={onAsk}>
          Ask Hearth to change
        </Button>
      )}
      <Button variant="outline" size="touch" onClick={onRemove}>
        Remove
      </Button>
    </PageHeader>
  );
};

const failures = {
  entry: "Couldn't load that Run.",
  automation: "Couldn't load this Automation.",
} as const;

const removeConsequence =
  "will be removed and won't run again. A Run already going finishes.";

const RemoveDialog = ({
  name,
  removing,
  onCancel,
  onRemove,
}: {
  name: string;
  removing: boolean;
  onCancel: () => void;
  onRemove: () => void;
}) => (
  <DecisionDialog
    title="Remove this Automation?"
    onClose={() => {
      if (!removing) {
        onCancel();
      }
    }}
  >
    <p className="text-muted-foreground mt-[14px] mb-5">
      {name} {removeConsequence}
    </p>
    <div className="flex flex-wrap justify-end gap-2">
      <Button
        variant="outline"
        size="touch"
        disabled={removing}
        onClick={onCancel}
      >
        Cancel
      </Button>
      <Button
        variant="destructive"
        size="touch"
        disabled={removing}
        onClick={onRemove}
      >
        Remove Automation
      </Button>
    </div>
  </DecisionDialog>
);

/** What the flow says above itself about the selected entry's detail. */
const EntryNotice = ({
  error,
  onRetry,
}: {
  error: Error | null;
  onRetry: () => void;
}) => {
  if (!error) {
    return null;
  }
  if (isNotFound(error)) {
    return (
      <StatusNotice className="mt-0 mb-4">
        That Run is no longer kept. Showing the plan.
      </StatusNotice>
    );
  }
  return (
    <Notice
      role="alert"
      className="mt-0 mb-4 flex flex-wrap items-center justify-between gap-x-4 gap-y-2"
    >
      <span>{failures.entry}</span>
      <Button variant="outline" size="touch" onClick={onRetry}>
        Try again
      </Button>
    </Notice>
  );
};

/** Quiet frames at the header's and columns' height while the Automation loads. */
const LoadingPage = () => (
  <div aria-hidden="true">
    <div className="mb-5 border-b pb-4">
      <div className="bg-gray-3 h-7 w-56 rounded-xs" />
      <div className="mt-2 h-[21px]" />
    </div>
    <div className="bg-gray-2 h-64 rounded-md" />
  </div>
);

const AutomationPageContent = ({ automationId }: { automationId: string }) => {
  const navigate = useNavigate();
  const workspace = useOptionalWorkspace();
  const phone = usePhoneLayout();
  const [searchParams, setSearchParams] = useSearchParams();
  const selectedId = searchParams.get("history_id") ?? undefined;
  const [view, setView] = useState<"graph" | "history">("graph");
  const [line, setLine] = useState<ActionLine>();
  const [requested, setRequested] = useState<boolean>();
  const [toggling, setToggling] = useState(false);
  const [runStarting, setRunStarting] = useState(false);
  const [confirming, setConfirming] = useState(false);
  const [removing, setRemoving] = useState(false);

  const automationRequest = useApi(`automation-${automationId}`, () =>
    getAutomation(automationId)
  );
  const automation = automationRequest.data;
  const [polling, setPolling] = useState(false);
  const history = useRunHistory(automationId, polling);
  const entryRequest = useAutomationHistoryEntry(
    automationId,
    selectedId,
    polling ? RUNNING_POLL_MS : null
  );
  const entry = entryRequest.data;
  // Poll only while a loaded Run or the drawn Run is still running.
  const running = anyRunning(history.summaries) || entryRunning(entry);
  if (running !== polling) {
    setPolling(running);
  }
  // An action that finishes after the page has gone acts on nothing.
  const mounted = useRef(true);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);
  const { refresh: refreshHistory } = history;
  const { refresh: refreshEntry } = entryRequest;
  useEffect(() => {
    // Coming back to the window rereads once; there is no background polling otherwise.
    const reread = () => {
      void refreshHistory();
      void refreshEntry();
    };
    window.addEventListener("focus", reread);
    return () => window.removeEventListener("focus", reread);
  }, [refreshHistory, refreshEntry]);

  const labels = useEntityLabels(
    useMemo(
      () => referenceIds(automation, entry ?? null, history.summaries),
      [automation, entry, history.summaries]
    )
  );

  const select = (id: string | null) => {
    const next = new URLSearchParams(searchParams);
    if (id) {
      next.set("history_id", id);
    } else {
      next.delete("history_id");
    }
    setSearchParams(next);
    if (id && phone) {
      setView("graph");
    }
  };

  if (!automation) {
    if (automationRequest.error && isNotFound(automationRequest.error)) {
      return (
        <div className={pageFrame}>
          <PageHeader title="This Automation no longer exists" />
          <Link className="text-link" to={automationsPath}>
            See your Automations
          </Link>
        </div>
      );
    }
    if (automationRequest.error) {
      return (
        <div className={pageFrame}>
          <Notice
            role="alert"
            className="mt-0 flex flex-wrap items-center justify-between gap-x-4 gap-y-2"
          >
            <span>{failures.automation}</span>
            <Button
              variant="outline"
              size="touch"
              onClick={() => {
                void automationRequest.refresh();
              }}
            >
              Try again
            </Button>
          </Notice>
        </div>
      );
    }
    return (
      <div className={pageFrame}>
        <LoadingPage />
      </div>
    );
  }

  const runNow = async () => {
    setRunStarting(true);
    setLine({ tone: "info", words: "Starting a Run…", pending: true });
    try {
      const run = await startManualRun(automationId);
      if (!mounted.current) {
        return;
      }
      setLine({ tone: "neutral", words: "Run started." });
      select(run.id);
    } catch (error) {
      if (!mounted.current) {
        return;
      }
      setLine(runNowLine(error));
      const skip = blockedSkipId(error);
      if (skip) {
        select(skip);
      }
    }
    setRunStarting(false);
    void history.refresh();
  };

  const toggle = async (enabled: boolean) => {
    setToggling(true);
    setRequested(enabled);
    setLine({
      tone: "info",
      words: enabled
        ? "Turning automatic Runs on…"
        : "Turning automatic Runs off…",
      pending: true,
    });
    try {
      // The saved Automation, not a reread that may fail, is what the switch shows.
      automationRequest.setData(await replaceEnablement(automation, enabled));
      setLine(undefined);
    } catch (error) {
      if (problemCode(error) === "revision_conflict") {
        setLine({
          tone: "warn",
          words:
            "It changed elsewhere, so nothing changed here. Showing the latest.",
        });
        await automationRequest.refresh();
      } else {
        setLine({
          tone: "error",
          words: enabled ? "Couldn't turn it on." : "Couldn't turn it off.",
        });
      }
    }
    setRequested(undefined);
    setToggling(false);
  };

  const remove = async () => {
    setRemoving(true);
    try {
      await deleteAutomation(automationId, automation.revision);
      if (mounted.current) {
        navigate(automationsPath);
      }
    } catch (error) {
      setConfirming(false);
      setRemoving(false);
      setLine({
        tone: "error",
        words:
          problemCode(error) === "revision_conflict"
            ? "It changed elsewhere, so it wasn't removed. Showing the latest."
            : "Couldn't remove it.",
      });
      void automationRequest.refresh();
    }
  };

  const document = graphDocument(automation);
  const drawn = entry && !entryRequest.error ? entry : undefined;
  const list = (
    <AutomationRunHistory
      summaries={history.summaries}
      selectedId={selectedId ?? null}
      selectedLoading={Boolean(selectedId) && entryRequest.loading && !entry}
      onSelect={select}
      status={history.status}
      onRetry={() => {
        void history.refresh();
      }}
      hasMore={history.hasMore}
      onLoadMore={() => {
        void history.loadEarlier();
      }}
      loadingMore={history.loadingEarlier}
      loadMoreFailed={history.earlierFailed}
      entityLabels={labels}
      headingLevel={2}
    />
  );
  const graph = (
    <div className="min-w-0">
      <EntryNotice
        error={selectedId ? entryRequest.error : null}
        onRetry={() => {
          void entryRequest.refresh();
        }}
      />
      {document ? (
        <div className="h-[min(78dvh,900px)] min-h-[480px]">
          <LazyAutomationFlow
            document={document}
            variant="panel"
            headingLevel={2}
            documentRevision={automation.revision}
            {...(drawn ? { historyEntry: drawn } : {})}
          />
        </div>
      ) : (
        <Notice role="alert" className="mt-0">
          This Automation cannot be shown here. Open it in Development to see
          exactly what is configured.
        </Notice>
      )}
    </div>
  );

  return (
    <div className={pageFrame}>
      <AutomationHeader
        automation={automation}
        line={line}
        toggling={toggling}
        requested={requested}
        runStarting={runStarting}
        onToggle={(enabled) => {
          void toggle(enabled);
        }}
        onRunNow={() => {
          void runNow();
        }}
        onAsk={
          workspace
            ? () => workspace.selectAutomation(automation, workspace.customize)
            : undefined
        }
        onRemove={() => setConfirming(true)}
        developmentHref={developmentAutomationPath(automationId, selectedId)}
      />
      {phone ? (
        <div className="grid gap-4">
          <SegmentedControl
            label="View"
            value={view}
            onValueChange={setView}
            size="touch"
            options={[
              { value: "graph", label: "Graph" },
              { value: "history", label: "History" },
            ]}
          />
          {/* Both stay mounted, so the flow keeps its pan, zoom and selection. */}
          <div hidden={view !== "graph"}>{graph}</div>
          <div hidden={view !== "history"}>{list}</div>
        </div>
      ) : (
        <div
          className={cn(
            "grid grid-cols-[minmax(0,340px)_minmax(0,1fr)] items-start gap-8"
          )}
        >
          {list}
          {graph}
        </div>
      )}
      {confirming && (
        <RemoveDialog
          name={automation.definition.name}
          removing={removing}
          onCancel={() => setConfirming(false)}
          onRemove={() => {
            void remove();
          }}
        />
      )}
    </div>
  );
};

/** An Automation's household page: its graph, its Run history, and its actions. */
export const AutomationPage = () => {
  const { automationId = "" } = useParams();
  const baseVersion = useBaseUrlVersion();
  return (
    <section className="flex-1 overflow-auto">
      <AutomationPageContent
        key={`${automationId}:${baseVersion}`}
        automationId={automationId}
      />
    </section>
  );
};
