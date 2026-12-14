import { useQuery, useQueryClient } from "@tanstack/react-query";
import { ChevronLeftIcon, ChevronRightIcon, XIcon } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import type { ReactNode } from "react";
import {
  Link,
  useNavigate,
  useParams,
  useSearchParams,
} from "react-router-dom";

import { automationJsonSource } from "../../api/automation-json";
import { deleteAutomation } from "../../api/automations";
import { ApiError, useBaseUrlVersion } from "../../api/client";
import { problemCode } from "../../api/problem";
import { refreshAfterEdit } from "../../api/query-client";
import type {
  Automation,
  AutomationHistoryEntry,
  AutomationHistorySummary,
  Collection,
} from "../../api/types";
import { Button } from "../../components/button";
import { Card } from "../../components/card";
import {
  DecisionDialog,
  DecisionDialogCancel,
  DecisionDialogDescription,
} from "../../components/decision-dialog";
import { usePhoneLayout } from "../../components/details-surface";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from "../../components/dialog";
import { Notice, StatusNotice } from "../../components/notice";
import { PageHeader } from "../../components/page-header";
import { cn } from "../../lib/utils";
import {
  AutomationDraftEditor,
  useAutomationDraftState,
} from "../workspace/automation-canvas";
import { useOptionalWorkspace } from "../workspace/workspace";
import {
  AutomationEditHeader,
  AutomationViewHeader,
} from "./automation-page-header";
import type { ActionLine } from "./automation-page-header";
import {
  automationDetailOptions,
  automationListKey,
  invalidateAutomationHistory,
  reconcileAutomation,
} from "./automation-queries";
import {
  automationReferenceIds,
  blockedSkipId,
  fetchAutomationHistoryPage,
  HISTORY_PAGE_LIMIT,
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
import { automationsPath } from "./paths";

/**
 * How often a running Run is reread while it is on screen. A Command settles
 * in seconds and a Wait lasts minutes, so 5 seconds keeps the drawn Run close
 * to live at 12 small requests a minute, and only while something runs.
 */
const RUNNING_POLL_MS = 5000;

/** The page's container, as the Dashboards library lays out a page. */
const pageFrame =
  "max-tablet:px-5 max-tablet:pt-4 mx-auto max-w-[1440px] px-7 pt-[22px] pb-10";

const canvasHeight =
  "max-tablet:h-[min(78dvh,900px)] max-tablet:min-h-[480px] tablet:min-h-0 tablet:flex-1";

const isNotFound = (error: Error | null) =>
  (error instanceof ApiError && error.status === 404) ||
  problemCode(error) === "not_found";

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
  const [history, setHistory] = useState<{
    firstPage: Collection<AutomationHistorySummary> | null;
    rows: AutomationHistorySummary[];
    cursor: string | null | undefined;
    earlier: "idle" | "loading" | "failed";
  }>({
    firstPage: null,
    rows: [],
    cursor: undefined,
    earlier: "idle",
  });
  // Incorporate each poll before paint, keeping rows pushed off the first page.
  if (first.data && first.data !== history.firstPage) {
    setHistory({
      ...history,
      firstPage: first.data,
      rows: mergeHistoryRows(first.data.items, history.rows),
    });
  }
  // The first page controls the cursor until an earlier page loads successfully.
  const cursor =
    history.cursor === undefined ? first.data?.next_cursor : history.cursor;
  const loadEarlier = async () => {
    if (!cursor || history.earlier === "loading") {
      return;
    }
    setHistory((current) => ({ ...current, earlier: "loading" }));
    try {
      const page = await fetchAutomationHistoryPage(
        automationId,
        cursor,
        HISTORY_PAGE_LIMIT
      );
      setHistory((current) => ({
        ...current,
        rows: mergeHistoryRows(current.rows, page.items),
        cursor: page.next_cursor ?? null,
        earlier: "idle",
      }));
    } catch {
      setHistory((current) => ({ ...current, earlier: "failed" }));
    }
  };
  let status: "loading" | "failed" | "ready" = "ready";
  if (!first.data) {
    status = first.error ? "failed" : "loading";
  }
  return {
    summaries: history.rows,
    stale: Boolean(first.data && first.error),
    status,
    hasMore: Boolean(cursor),
    loadingEarlier: history.earlier === "loading",
    earlierFailed: history.earlier === "failed",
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
    // The page says it cannot draw this one.
  }
  return source === undefined
    ? undefined
    : { source, definition: automation.definition };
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
  onRemove: () => Promise<void>;
}) => (
  <DecisionDialog
    title="Remove this Automation?"
    onClose={onCancel}
    pending={removing}
  >
    <DecisionDialogDescription>
      {name} {removeConsequence}
    </DecisionDialogDescription>
    <div className="flex flex-wrap justify-end gap-2">
      <DecisionDialogCancel
        render={<Button variant="outline" size="touch" disabled={removing} />}
      >
        Cancel
      </DecisionDialogCancel>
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

const ReadFailureNotice = ({
  message,
  onRetry,
}: {
  message: string;
  onRetry: () => Promise<unknown>;
}) => (
  <Notice
    role="alert"
    className="mt-0 mb-4 flex flex-wrap items-center justify-between gap-x-4 gap-y-2"
  >
    <span>{message}</span>
    <Button variant="outline" size="touch" onClick={onRetry}>
      Try again
    </Button>
  </Notice>
);

const EntryNotice = ({
  error,
  stale,
  onRetry,
}: {
  error: Error | null;
  stale: boolean;
  onRetry: () => Promise<unknown>;
}) => {
  if (!error) {
    return null;
  }
  if (!stale && isNotFound(error)) {
    return (
      <StatusNotice className="mt-0 mb-4">
        That Run is no longer kept. Showing the plan.
      </StatusNotice>
    );
  }
  return (
    <ReadFailureNotice
      message={stale ? "Couldn't refresh that Run." : failures.entry}
      onRetry={onRetry}
    />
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

/**
 * Edit opens this Automation's draft in place of the drawing, as Development
 * does, and Ask opens it in the composer.
 */
const useEditHere = (
  workspace: ReturnType<typeof useOptionalWorkspace>,
  automationId: string,
  automation: Automation | null | undefined
) => {
  const editing =
    workspace?.automationDraft?.base?.automation_id === automationId;
  if (!workspace || !automation || editing) {
    return { editing, edit: undefined, ask: undefined };
  }
  return {
    editing,
    edit: () => workspace.selectAutomation(automation),
    ask: () => workspace.selectAutomation(automation, workspace.customize),
  };
};

/** The workspace reconciles the saved revision before we close the editor. */
const EditingHeader = ({ settings }: { settings: ReactNode }) => {
  const { workspace, draft, invalid, unsaved, saving } =
    useAutomationDraftState();
  const [saved, setSaved] = useState(false);
  const { closeDraft } = workspace;
  useEffect(() => {
    if (saved && !draft.dirty) {
      closeDraft();
    }
  }, [saved, draft.dirty, closeDraft]);
  return (
    <AutomationEditHeader
      settings={settings}
      name={draft.document.definition.name}
      unsaved={unsaved}
      saving={saving}
      invalid={invalid}
      onAsk={() => workspace.customize()}
      onCancel={() => closeDraft()}
      onSave={() => workspace.save().then(setSaved)}
      onSaveAsNew={() => workspace.save(true)}
    />
  );
};

/** History beside the flow on wider screens, and as a bottom sheet on phones. */
const HistorySurface = ({
  phone,
  onClose,
  children,
}: {
  phone: boolean;
  onClose: () => void;
  /** The list, given the close button to put beside its heading. */
  children: (close: ReactNode) => ReactNode;
}) => {
  const close = (
    <Button
      variant="ghost"
      size="icon-touch"
      className="-me-2"
      aria-label="Close History"
      title="Close History"
      onClick={onClose}
    >
      <XIcon />
    </Button>
  );
  return phone ? (
    <Dialog
      open
      presentation="sheet"
      onOpenChange={(open) => !open && onClose()}
    >
      <DialogContent className="max-h-[75dvh]">
        <DialogTitle className="sr-only">History</DialogTitle>
        <DialogDescription className="sr-only">
          Choose a Run or Skip to draw it on the flow
        </DialogDescription>
        {children(close)}
      </DialogContent>
    </Dialog>
  ) : (
    <Card
      data-slot="automation-history-panel"
      className={cn(
        "border-gray-4 bg-background overflow-y-auto px-4 py-3",
        canvasHeight
      )}
    >
      {children(close)}
    </Card>
  );
};

/** Beside a drawn Run's summary: the older and newer loaded entry, and the plan. */
const RunControls = ({
  summaries,
  selectedId,
  onSelect,
}: {
  summaries: readonly AutomationHistorySummary[];
  selectedId: string;
  onSelect: (id: string | null) => void;
}) => {
  const index = summaries.findIndex((summary) => summary.id === selectedId);
  const older = index === -1 ? null : summaries[index + 1];
  const newer = index > 0 ? summaries[index - 1] : null;
  return (
    <>
      <Button
        variant="ghost"
        size="icon-touch"
        aria-label="Older Run"
        title="Older Run"
        disabled={!older}
        onClick={() => older && onSelect(older.id)}
      >
        <ChevronLeftIcon />
      </Button>
      <Button
        variant="ghost"
        size="icon-touch"
        aria-label="Newer Run"
        title="Newer Run"
        disabled={!newer}
        onClick={() => newer && onSelect(newer.id)}
      >
        <ChevronRightIcon />
      </Button>
      <Button variant="outline" size="touch" onClick={() => onSelect(null)}>
        <XIcon />
        Show the plan
      </Button>
    </>
  );
};

/** The saved Automation drawn on the flow, with the selected Run over it. */
const AutomationDrawing = ({
  document,
  revision,
  drawn,
  summaries,
  selectedId,
  onSelect,
}: {
  document: ReturnType<typeof graphDocument>;
  revision: number;
  drawn: AutomationHistoryEntry | undefined;
  summaries: readonly AutomationHistorySummary[];
  selectedId: string | undefined;
  onSelect: (id: string | null) => void;
}) =>
  document ? (
    <div className={canvasHeight}>
      <LazyAutomationFlow
        document={document}
        variant="panel"
        headingLevel={2}
        documentRevision={revision}
        runControls={
          selectedId && (
            <RunControls
              summaries={summaries}
              selectedId={selectedId}
              onSelect={onSelect}
            />
          )
        }
        {...(drawn ? { historyEntry: drawn } : {})}
      />
    </div>
  ) : (
    <Notice role="alert" className="mt-0">
      This Automation cannot be shown here.
    </Notice>
  );

const useAutomationDetail = (version: number, automationId: string) => {
  const request = useQuery(automationDetailOptions(version, automationId));
  return {
    automation: request.data ?? null,
    detailError: request.isFetching ? null : request.error,
    refetch: request.refetch,
  };
};

const AutomationPageContent = ({
  automationId,
  version,
}: {
  automationId: string;
  version: number;
}) => {
  const client = useQueryClient();
  const navigate = useNavigate();
  const workspace = useOptionalWorkspace();
  const phone = usePhoneLayout();
  const [searchParams, setSearchParams] = useSearchParams();
  const selectedId = searchParams.get("history_id") ?? undefined;
  // History opens on demand; a link to a Run opens it beside the drawn Run.
  const [historyOpen, setHistoryOpen] = useState(
    () => Boolean(selectedId) && !phone
  );
  const [line, setLine] = useState<ActionLine>();
  const [requested, setRequested] = useState<boolean>();
  const [settings, setSettings] = useState<HTMLDivElement | null>(null);
  const [toggling, setToggling] = useState(false);
  const [runStarting, setRunStarting] = useState(false);
  const [confirming, setConfirming] = useState(false);
  const [removing, setRemoving] = useState(false);

  const { automation, detailError, refetch } = useAutomationDetail(
    version,
    automationId
  );
  const retryDetail = () => refetch();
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
  // After unmount, completed writes still reconcile the original Core's cache.
  const mounted = useRef(true);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);
  const { editing, edit, ask } = useEditHere(
    workspace,
    automationId,
    automation
  );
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
      setHistoryOpen(false);
    }
  };

  if (!automation) {
    if (isNotFound(detailError)) {
      return (
        <div className={pageFrame}>
          <PageHeader title="This Automation no longer exists" />
          <Link className="text-link" to={automationsPath}>
            See your Automations
          </Link>
        </div>
      );
    }
    if (detailError) {
      return (
        <div className={pageFrame}>
          <ReadFailureNotice
            message={failures.automation}
            onRetry={retryDetail}
          />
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
      void invalidateAutomationHistory(client, version, automationId);
      if (!mounted.current) {
        return;
      }
      setLine({ tone: "neutral", words: "Run started." });
      select(run.id);
    } catch (error) {
      const skip = blockedSkipId(error);
      if (skip) {
        void invalidateAutomationHistory(client, version, automationId);
      }
      if (!mounted.current) {
        return;
      }
      setLine(runNowLine(error));
      if (skip) {
        select(skip);
      } else if (!manualRunProblem(error)) {
        void history.refresh();
      }
    }
    setRunStarting(false);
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
      const saved = await replaceEnablement(automation, enabled);
      await reconcileAutomation(client, version, saved);
      setLine(undefined);
    } catch (error) {
      if (!mounted.current) {
        return;
      }
      if (problemCode(error) === "revision_conflict") {
        setLine({
          tone: "warn",
          words: "It changed elsewhere, so nothing changed here.",
        });
        await refetch();
      } else if (error instanceof ApiError) {
        setLine({
          tone: "error",
          words: enabled ? "Couldn't turn it on." : "Couldn't turn it off.",
        });
      } else {
        setLine({
          tone: "warn",
          words: "Hearth couldn't confirm the change.",
        });
        await refetch();
      }
    }
    setRequested(undefined);
    setToggling(false);
  };

  const remove = async () => {
    setRemoving(true);
    try {
      await deleteAutomation(automationId, automation.revision);
      void refreshAfterEdit(client, automationListKey(version));
      if (mounted.current) {
        navigate(automationsPath);
      }
    } catch (error) {
      if (!mounted.current) {
        return;
      }
      setConfirming(false);
      setRemoving(false);
      setLine({
        tone: "error",
        words:
          problemCode(error) === "revision_conflict"
            ? "It changed elsewhere, so it wasn't removed."
            : "Hearth couldn't confirm removal.",
      });
      void retryDetail();
    }
  };

  const document = graphDocument(automation);
  const drawn = entry ?? undefined;
  const list = (close: ReactNode) => (
    <AutomationRunHistory
      summaries={history.summaries}
      selectedId={selectedId ?? null}
      selectedLoading={Boolean(selectedId) && entryRequest.loading && !entry}
      onSelect={select}
      status={history.status}
      onRetry={() => history.refresh()}
      hasMore={history.hasMore}
      onLoadMore={() => history.loadEarlier()}
      loadingMore={history.loadingEarlier}
      loadMoreFailed={history.earlierFailed}
      entityLabels={labels}
      headingLevel={2}
      headerAction={close}
    />
  );
  const graph = (
    <div className="tablet:flex tablet:flex-col min-w-0">
      {editing ? (
        <AutomationDraftEditor
          settingsHost={settings}
          editor
          headingLevel={2}
          className={canvasHeight}
        />
      ) : (
        <AutomationDrawing
          document={document}
          revision={automation.revision}
          drawn={drawn}
          summaries={history.summaries}
          selectedId={selectedId}
          onSelect={select}
        />
      )}
    </div>
  );
  const showHistory = historyOpen && !editing;

  return (
    <div
      className={cn(
        pageFrame,
        "tablet:flex tablet:h-full tablet:flex-col tablet:pb-4"
      )}
    >
      {editing ? (
        <EditingHeader settings={<div ref={setSettings} />} />
      ) : (
        <AutomationViewHeader
          name={automation.definition.name}
          enabled={requested ?? automation.definition.enabled}
          toggling={toggling}
          line={line}
          runStarting={runStarting}
          history={{
            open: historyOpen,
            onToggle: () => setHistoryOpen((open) => !open),
          }}
          onToggle={(enabled) => {
            void toggle(enabled);
          }}
          onRunNow={runNow}
          onEdit={edit}
          onAsk={ask}
          onRemove={() => setConfirming(true)}
        />
      )}
      {detailError && (
        <ReadFailureNotice
          message="Couldn't refresh this Automation. Showing the last known version."
          onRetry={retryDetail}
        />
      )}
      <EntryNotice
        error={selectedId ? entryRequest.error : null}
        stale={Boolean(entry)}
        onRetry={() => entryRequest.refresh()}
      />
      <div
        className={cn(
          "tablet:min-h-[480px] tablet:flex-1 tablet:grid-rows-1 grid gap-4",
          showHistory && !phone && "grid-cols-[minmax(0,1fr)_340px]"
        )}
      >
        {graph}
        {showHistory && (
          <HistorySurface phone={phone} onClose={() => setHistoryOpen(false)}>
            {(close) => (
              <>
                {history.stale && (
                  <ReadFailureNotice
                    message="Couldn't refresh History."
                    onRetry={() => history.refresh()}
                  />
                )}
                {list(close)}
              </>
            )}
          </HistorySurface>
        )}
      </div>
      {confirming && (
        <RemoveDialog
          name={automation.definition.name}
          removing={removing}
          onCancel={() => setConfirming(false)}
          onRemove={remove}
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
        version={baseVersion}
      />
    </section>
  );
};
