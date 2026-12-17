import { useQuery, useQueryClient } from "@tanstack/react-query";
import { ChevronLeftIcon, ChevronRightIcon, XIcon } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import type { ReactNode } from "react";
import { createPortal } from "react-dom";
import {
  Link,
  useLocation,
  useNavigate,
  useParams,
  useSearchParams,
} from "react-router-dom";

import { automationJsonSource } from "../../api/automation-json";
import { deleteAutomation } from "../../api/automations";
import { ApiError, useBaseUrlVersion } from "../../api/client";
import { problemCode } from "../../api/problem";
import type {
  Automation,
  AutomationHistoryEntry,
  AutomationHistorySummary,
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
import { SegmentedControl } from "../../components/segmented-control";
import { cn } from "../../lib/utils";
import { useOptionalConversations } from "../conversation/conversations-provider";
import { usePhoneBarSlot } from "../workspace/phone-bar-slot";
import { useOptionalWorkspace } from "../workspace/workspace";
import { AutomationChat } from "./automation-chat";
import type { PanelQuestion } from "./automation-chat";
import {
  AutomationDraftEditor,
  useAutomationDraftState,
} from "./automation-draft-editor";
import {
  AutomationEditHeader,
  AutomationViewHeader,
} from "./automation-page-header";
import type { ActionLine, AutomaticRuns } from "./automation-page-header";
import {
  automationDetailOptions,
  invalidateAutomationHistory,
  reconcileAutomation,
  reconcileAutomationRemoval,
} from "./automation-queries";
import {
  automationReferenceIds,
  blockedSkipId,
  manualRunProblem,
  replaceEnablement,
  startManualRun,
  useAutomationHistoryEntry,
  useEntityLabels,
} from "./automation-requests";
import { AutomationRunHistory } from "./automation-run-history";
import { editAutomationDocument } from "./document";
import { LazyAutomationFlow } from "./flow/lazy-automation-flow";
import { automationsPath } from "./paths";
import { useRunHistory } from "./use-run-history";

/**
 * How often a running Run is reread while it is on screen. A Command settles
 * in seconds and a Wait lasts minutes, so 5 seconds keeps the drawn Run close
 * to live at 12 small requests a minute, and only while something runs.
 */
const RUNNING_POLL_MS = 5000;

/** The page's padding, as the Dashboards library lays out a page. */
const framePadding = "max-tablet:px-5 max-tablet:pt-4 px-7 pt-[22px] pb-10";

/** A page of words keeps the library's readable width. */
const pageFrame = cn(framePadding, "mx-auto max-w-[1440px]");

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

const useChatPanel = (closeHistory?: () => void) => {
  const { state } = useLocation();
  const [params, setParams] = useSearchParams();
  const source = params.get("conversation");
  const [visible, setVisible] = useState<boolean | undefined>(
    !!source || state?.chatOpen || undefined
  );
  const [conversation, setConversation] = useState<string | null>(source);
  const conversations = useOptionalConversations();
  const [question, setQuestion] = useState<PanelQuestion | null>(null);
  const phone = usePhoneLayout();
  const phoneBar = usePhoneBarSlot();
  const graph = useRef<HTMLDivElement>(null);
  const show = (next: boolean) => {
    if (next) {
      closeHistory?.();
    }
    setVisible(next);
  };
  const showCanvas = () => {
    if (phone) {
      setVisible(false);
    }
    requestAnimationFrame(() => graph.current?.focus());
  };
  return {
    creation: {
      chatOpen: !!visible,
      onSaved: (id: string, artifacts: string[]) => {
        if (conversation) {
          conversations?.associateAutomation(conversation, id, artifacts);
        }
      },
    },
    // The flow is a surface to look across, so it takes the full width.
    frame: cn(
      framePadding,
      "tablet:flex tablet:h-full tablet:flex-col tablet:pb-4",
      visible &&
        "max-tablet:flex max-tablet:h-full max-tablet:flex-col max-tablet:pb-0"
    ),
    graphRef: (element: HTMLDivElement | null) => {
      graph.current = element;
    },
    visible: !!visible,
    handleToggle: () => show(!visible),
    close: () => {
      if (visible) {
        show(false);
      }
    },
    tabs:
      phoneBar &&
      createPortal(
        <SegmentedControl
          label="Automation panels"
          size="touch"
          value={visible ? "chat" : "editor"}
          options={[
            { value: "chat", label: "Chat" },
            { value: "editor", label: "Editor" },
          ]}
          onValueChange={(value) => show(value === "chat")}
        />,
        phoneBar
      ),
    panel: (editing: boolean, automation?: Automation) =>
      visible !== undefined && (
        <div className={cn("min-h-0 min-w-0", !visible && "hidden")}>
          <AutomationChat
            initialConversation={source}
            onConversation={setConversation}
            onNew={() => {
              if (source) {
                const next = new URLSearchParams(params);
                next.delete("conversation");
                setParams(next, { replace: true });
              }
            }}
            automation={automation}
            visible={visible}
            editing={editing}
            question={question}
            setQuestion={setQuestion}
            showCanvas={showCanvas}
          />
        </div>
      ),
    graphClass: cn(
      "tablet:flex tablet:flex-col min-w-0",
      visible && "max-tablet:hidden"
    ),
    gridClass: cn(
      "tablet:min-h-[480px] tablet:flex-1 tablet:grid-rows-1 grid gap-4",
      visible &&
        "tablet:grid-cols-[minmax(0,1fr)_clamp(330px,30vw,440px)] min-h-0 flex-1 grid-rows-1"
    ),
  };
};

/** The workspace reconciles the saved revision before we close the editor. */
const EditingHeader = ({
  runs,
  settings,
  chat,
}: {
  settings: ReactNode;
  runs?: AutomaticRuns;
  chat: ReturnType<typeof useChatPanel>;
}) => {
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
      runs={
        draft.mode === "create"
          ? {
              afterSave: true,
              enabled: draft.document.definition.enabled,
              toggling: false,
              line: undefined,
              onToggle: (enabled) =>
                workspace.editAutomation(
                  editAutomationDocument(
                    draft.document,
                    ["enabled"],
                    JSON.stringify(enabled)
                  )
                ),
            }
          : runs
      }
      settings={settings}
      name={draft.document.definition.name}
      unsaved={unsaved}
      saving={saving}
      invalid={invalid}
      onAsk={chat.handleToggle}
      chatOpen={chat.visible}
      onCancel={() =>
        draft.mode === "create"
          ? workspace.startFresh(() =>
              workspace.navigateRetainingDraft(automationsPath)
            )
          : closeDraft()
      }
      onSave={() =>
        workspace
          .save(false, draft.mode === "create" ? chat.creation : undefined)
          .then(setSaved)
      }
      onSaveAsNew={draft.base ? () => workspace.save(true) : undefined}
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
  historyVisible,
  onSelect,
}: {
  summaries: readonly AutomationHistorySummary[];
  selectedId: string;
  historyVisible: boolean;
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
      {!historyVisible && (
        <Button variant="outline" size="touch" onClick={() => onSelect(null)}>
          <XIcon />
          Show the plan
        </Button>
      )}
    </>
  );
};

/** The saved Automation drawn on the flow, with the selected Run over it. */
const AutomationDrawing = ({
  document,
  revision,
  drawn,
  runControls,
}: {
  document: ReturnType<typeof graphDocument>;
  revision: number;
  drawn: AutomationHistoryEntry | undefined;
  runControls: ReactNode;
}) =>
  document ? (
    <div className={canvasHeight}>
      <LazyAutomationFlow
        document={document}
        variant="panel"
        headingLevel={2}
        documentRevision={revision}
        runControls={runControls}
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

const pageActions = (
  workspace: ReturnType<typeof useOptionalWorkspace>,
  automation: Automation | null,
  chat: ReturnType<typeof useChatPanel>
) => {
  if (!workspace || !automation) {
    return { editing: false };
  }
  return {
    editing: workspace.automationDraft?.base?.automation_id === automation.id,
    edit: () => workspace.selectAutomation(automation),
    duplicate: () => workspace.newAutomation(automation),
    ask: chat.handleToggle,
    tabs: chat.tabs,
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
  const entryRequest = useAutomationHistoryEntry(
    automationId,
    selectedId,
    polling ? RUNNING_POLL_MS : null
  );
  const entry = entryRequest.data;
  const running = entryRunning(entry);
  if (running !== polling) {
    setPolling(running);
  }
  const history = useRunHistory(automationId, running);
  // After unmount, completed writes still reconcile the original Core's cache.
  const mounted = useRef(true);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);
  const chat = useChatPanel(() => setHistoryOpen(false));
  const { editing, edit, duplicate, ask, tabs } = pageActions(
    workspace,
    automation,
    chat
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
    if (phone) {
      setHistoryOpen(false);
    }
  };

  const handleCloseHistory = () => {
    setHistoryOpen(false);
    if (selectedId !== undefined) {
      select(null);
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

  const refreshEnablement = async () => {
    const latest = await refetch();
    if (editing && mounted.current && latest.isSuccess) {
      workspace?.selectAutomation(latest.data);
    }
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
      if (editing && mounted.current) {
        workspace?.selectAutomation(saved);
      }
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
        await refreshEnablement();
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
        await refreshEnablement();
      }
    }
    setRequested(undefined);
    setToggling(false);
  };

  const remove = async () => {
    setRemoving(true);
    try {
      await deleteAutomation(automationId, automation.revision);
      await reconcileAutomationRemoval(client, version, automationId);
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

  const runs = {
    enabled: requested ?? automation.definition.enabled,
    toggling,
    line,
    onToggle: toggle,
  };
  const document = graphDocument(automation);
  const drawn = entry ?? undefined;
  const { onFilterChange: handleFilterChange } = history;
  const list = (close: ReactNode) => (
    <AutomationRunHistory
      summaries={history.summaries}
      selectedId={selectedId ?? null}
      filter={history.filter}
      counts={history.counts}
      onFilterChange={handleFilterChange}
      refreshFailed={history.refreshFailed}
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
  const showHistory = historyOpen && !editing;
  const graph = (
    <div
      className={chat.graphClass}
      ref={(element) => chat.graphRef(element)}
      tabIndex={-1}
    >
      {editing ? (
        <AutomationDraftEditor
          toggling={toggling}
          settingsHost={settings}
          className={canvasHeight}
        />
      ) : (
        <AutomationDrawing
          document={document}
          revision={automation.revision}
          drawn={drawn}
          runControls={
            selectedId && (
              <RunControls
                summaries={history.summaries}
                selectedId={selectedId}
                historyVisible={showHistory}
                onSelect={select}
              />
            )
          }
        />
      )}
    </div>
  );
  return (
    <div className={chat.frame}>
      {editing ? (
        <EditingHeader
          runs={runs}
          chat={chat}
          settings={<div ref={setSettings} />}
        />
      ) : (
        <AutomationViewHeader
          name={automation.definition.name}
          runs={runs}
          onDuplicate={document && duplicate}
          runStarting={runStarting}
          history={{
            open: historyOpen,
            onToggle: () => {
              if (historyOpen) {
                handleCloseHistory();
              } else {
                chat.close();
                setHistoryOpen(true);
              }
            },
          }}
          onRunNow={runNow}
          onEdit={edit}
          onAsk={ask}
          chatOpen={chat.visible}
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
          chat.gridClass,
          showHistory &&
            !phone &&
            "grid-cols-[minmax(0,1fr)_clamp(340px,22vw,480px)]"
        )}
      >
        {graph}
        {tabs}
        {chat.panel(editing, automation)}
        {showHistory && (
          <HistorySurface phone={phone} onClose={handleCloseHistory}>
            {list}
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

const NewAutomationPage = () => {
  const workspace = useOptionalWorkspace();
  const [settings, setSettings] = useState<HTMLDivElement | null>(null);
  const chat = useChatPanel();
  const creating = workspace?.automationDraft?.mode === "create";
  const initialized = useRef(false);
  useEffect(() => {
    if (initialized.current || !workspace) {
      return;
    }
    initialized.current = true;
    if (!creating) {
      workspace.newAutomation();
    }
  }, [workspace, creating]);
  if (!creating) {
    return null;
  }
  return (
    <div className={chat.frame}>
      <EditingHeader chat={chat} settings={<div ref={setSettings} />} />
      {chat.tabs}
      <div className={chat.gridClass}>
        <div
          className={chat.graphClass}
          ref={(element) => chat.graphRef(element)}
          tabIndex={-1}
        >
          <AutomationDraftEditor
            settingsHost={settings}
            className={canvasHeight}
          />
        </div>
        {chat.panel(true)}
      </div>
    </div>
  );
};

/** An Automation's household page: its graph, its Run history, and its actions. */
export const AutomationPage = () => {
  const { automationId = "" } = useParams();
  const baseVersion = useBaseUrlVersion();
  return (
    <section className="flex-1 overflow-auto">
      {automationId === "new" ? (
        <NewAutomationPage key={baseVersion} />
      ) : (
        <AutomationPageContent
          key={`${automationId}:${baseVersion}`}
          automationId={automationId}
          version={baseVersion}
        />
      )}
    </section>
  );
};
