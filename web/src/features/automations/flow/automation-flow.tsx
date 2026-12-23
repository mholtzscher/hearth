import "@xyflow/react/dist/style.css";
import { Background, ReactFlow, ReactFlowProvider } from "@xyflow/react";
import type { NodeChangeset } from "@xyflow/react";
import { SettingsIcon } from "lucide-react";
import {
  useCallback,
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
} from "react";
import type { ReactNode, RefObject } from "react";
import { createPortal } from "react-dom";

import type { AutomationHistoryEntry } from "../../../api/types";
import { Button } from "../../../components/button";
import { Card } from "../../../components/card";
import { usePhoneLayout } from "../../../components/details-surface";
import { cn } from "../../../lib/utils";
import {
  deviceTimeNote,
  useHouseholdTime,
} from "../../household/household-settings";
import { useMinuteClock } from "../../views/cards/observation";
import type { AutomationReferences } from "../automation-references";
import { readAutomationDocument } from "../document";
import type { AutomationDocument } from "../document";
import { draftChanges } from "../draft-changes";
import { drawnDocument } from "../drawn-document";
import { graphStartId } from "../graph/graph-model";
import type { NewTriggerDraft } from "../trigger-editor";
import { ReadDeviceDialog } from "./data-step-fields";
import { FlowChrome } from "./flow-chrome";
import {
  canStart,
  conditionStart,
  deleteStep,
  insertStep,
  within,
} from "./flow-edits";
import type { EditContext, NewStepKind } from "./flow-edits";
import { commandStart, flowReferences, useFlowFacts } from "./flow-facts";
import type { FlowFacts } from "./flow-facts";
import { focusTarget, describeFlow, startNodeId } from "./flow-model";
import type {
  FlowEdgeModel,
  FlowModel,
  FlowNodeData,
  InsertPoint,
} from "./flow-model";
import { FlowPanel, panelTitle } from "./flow-panel";
import { DraftRecovery, FlowPanelHost } from "./flow-panel-host";
import {
  FlowActionsContext,
  FlowRunContext,
  FlowWordsContext,
  edgeTypes,
  nodeTypes,
} from "./flow-parts";
import type { ChoiceLane, FlowActions, FlowEdge, FlowNode } from "./flow-parts";
import { describeFlowRun } from "./flow-run";
import type { FlowRun } from "./flow-run";
import { flowSummaries } from "./flow-summaries";
import type { FlowWords } from "./flow-summaries";
import { toolTitles } from "./panel-header";
import { pathOf, useFlowDrag } from "./use-flow-drag";
import { useFlowHistory } from "./use-flow-history";
import { useFlowKeys } from "./use-flow-keys";
import {
  previewMaxHeight,
  sheetBelow,
  useFlowViewport,
  usePanelExtent,
} from "./use-flow-viewport";
import type { Box } from "./use-flow-viewport";

export type FlowMode = "view" | "edit";

/**
 * `panel` fills a host that owns the name, mode and saving: the workspace
 * canvas and the Automation page. `preview` is a read-only picture that never
 * captures page scrolling: a conversation message.
 */
export type FlowVariant = "panel" | "preview";

interface DraftProps {
  saved?: AutomationDocument | null;
  suggestionPast?: AutomationDocument[];
  onFocusTarget?: (target?: string) => void;
}

export interface AutomationFlowProps extends DraftProps {
  document: AutomationDocument;
  variant: FlowVariant;
  /** Host-controlled mode. `preview` and a drawn Run are always "view". */
  mode?: FlowMode;
  /** Editor action slot in the page or workspace header. */
  settingsHost?: HTMLElement | null;
  /** Every accepted change, including undo and redo. Absent means read-only. */
  onChange?: (document: AutomationDocument) => void;
  /** False while a field in the panel holds text it can't apply yet. */
  onValidityChange?: (valid: boolean) => void;
  /** A Run or Skip to draw. The flow draws the definition it ran on. */
  historyEntry?: AutomationHistoryEntry;
  /** The revision of `document`, so a Skip of that revision shows its Steps. */
  documentRevision?: number;
  /**
   * Refuses every edit while the host saves, so nothing accepted is lost when
   * the save replaces the draft. Nothing else about the canvas changes.
   */
  frozen?: boolean;
  /** The host's controls for a drawn Run, beside its summary: step and leave. */
  runControls?: ReactNode;
  /** Level of the heading that names the Automation and labels the region. */
  headingLevel?: 2 | 3 | 4;
  /** Show the heading; it is always there for assistive technology. */
  showHeading?: boolean;
  className?: string;
}

/**
 * React Flow's theme variables mapped onto Hearth's tokens; they inherit into
 * every part of the canvas.
 */
const flowTheme = [
  "bg-background border-gray-4 relative w-full overflow-hidden p-0",
  "[--xy-background-color:var(--background)] [--xy-background-pattern-dots-color:var(--gray-4)]",
  "[--xy-edge-stroke:var(--gray-5)] [--xy-edge-stroke-selected:var(--violet)] [--xy-edge-stroke-width:1]",
  "[--xy-controls-button-background-color:var(--card)] [--xy-controls-button-background-color-hover:var(--gray-3)]",
  "[--xy-controls-button-color:var(--foreground)] [--xy-controls-button-color-hover:var(--foreground)]",
  "[--xy-controls-button-border-color:var(--border)] [--xy-controls-box-shadow:none]",
  "[--xy-minimap-background-color:var(--gray-1)] [--xy-minimap-mask-background-color:rgb(0_0_0/0.6)]",
  "[--xy-minimap-node-background-color:var(--gray-4)] [--xy-minimap-node-stroke-color:transparent]",
].join(" ");

const movable = (data: FlowNodeData) =>
  data.kind === "step" || data.kind === "check";

/** Parts that open no panel: they are neither selected nor focused. */
const inert = new Set<FlowNodeData["kind"]>([
  "join",
  "noop",
  "stop",
  "end",
  "omitted",
]);

/** The selected card whose panel is open: none while dragging or for inert parts. */
const panelOf = (
  selected: string | null,
  byId: ReadonlyMap<string, FlowNodeData>,
  dragging: boolean
) => {
  const data = selected ? byId.get(selected) : undefined;
  return selected && data && !dragging && !inert.has(data.kind)
    ? { id: selected, data }
    : undefined;
};

/** Prefer a power Entity for new Steps: turning something on is the common first Action. */
const editContextOf = (facts: FlowFacts): EditContext => ({
  ...conditionStart(facts.entities),
  command: commandStart(facts.entities),
  destinationId: facts.destinations[0]?.id,
});

/** The one sentence a drawn entry adds above the plan, or a placeholder while times load. */
const RunSummary = ({
  run,
  pending,
  deviceTime,
  controls,
}: {
  run: FlowRun | undefined;
  pending: boolean;
  deviceTime: boolean;
  controls: ReactNode;
}) => {
  if (!(pending || run)) {
    return null;
  }
  return (
    <Card
      data-slot="flow-run-bar"
      size="compact"
      className="border-gray-4 bg-background mb-3 flex min-h-11 flex-wrap items-center justify-between gap-x-3 gap-y-1 py-1 ps-3.5 pe-1"
    >
      {pending ? (
        <p
          data-slot="flow-run-summary-pending"
          aria-busy="true"
          className="m-0 h-5 min-w-0 flex-1"
        >
          <span className="bg-gray-3 inline-block h-3.5 w-64 max-w-full rounded-xs" />
        </p>
      ) : (
        <p
          data-slot="flow-run-summary"
          // Wraps the controls under it before it gets narrower than this.
          className="text-label text-gray-9 m-0 min-w-[min(100%,20rem)] flex-1"
        >
          {run?.summary}
          {deviceTime && (
            <span className="text-caption text-muted-foreground block">
              {deviceTimeNote}
            </span>
          )}
        </p>
      )}
      {controls && (
        <div className="ms-auto flex items-center gap-1">{controls}</div>
      )}
    </Card>
  );
};

interface CanvasProps extends DraftProps {
  standalone: boolean;
  settingsHost?: HTMLElement | null;
  initial: AutomationDocument;
  variant: FlowVariant;
  editable: boolean;
  onChange: ((document: AutomationDocument) => void) | undefined;
  onValidityChange: ((valid: boolean) => void) | undefined;
  facts: FlowFacts;
  refs: AutomationReferences;
  run: FlowRun | undefined;
  historyModel: FlowModel | undefined;
  frozen: boolean;
}

const choicePaths = (
  edges: readonly FlowEdgeModel[],
  byId: ReadonlyMap<string, FlowNodeData>,
  getBox: (id: string) => Box,
  words: FlowWords,
  triggers: AutomationDocument["definition"]["triggers"],
  branches?: Map<string, string>
) => {
  const choices = new Map<string, ChoiceLane[]>();
  const paths = new Map<string, string>();
  const center = (id: string) => {
    const box = getBox(id);
    return box.x + box.width / 2;
  };
  for (const edge of edges) {
    const source = byId.get(edge.source);
    if (source?.kind !== "check" || source.step.kind !== "choose") {
      continue;
    }
    const summary = edge.branch
      ? words.conditionCard(
          edge.branch.condition,
          edge.branch.path,
          triggers,
          true
        )
      : undefined;
    const label = summary
      ? [summary.subject, summary.detail].filter(Boolean).join(" ")
      : edge.label;
    if (!label) {
      continue;
    }
    const lanes = choices.get(edge.source) ?? [];
    const branch = source.step.branches[lanes.length];
    const mark =
      branch && branches?.get(`branch:${source.step.id}/${branch.id}`);
    lanes.push({
      target: edge.target,
      label: mark ? `${mark} · ${label}` : label,
      mark,
      parts: summary?.parts,
      offset: center(edge.target) - center(edge.source),
      code: summary?.code,
    });
    choices.set(edge.source, lanes);
    paths.set(edge.target, label);
  }
  return { choices, paths };
};

const usePanelValidity = (
  onValidityChange: CanvasProps["onValidityChange"],
  narrow: boolean
) => {
  // Reparenting a field remounts it. Keep its host through correction too:
  // the first valid digit of a replacement can release the hold mid-keystroke.
  const [draft, setDraft] = useState<{
    sheet: boolean;
    status: "held" | "blocked" | "corrected";
  } | null>(null);
  const guard = useCallback(
    <T,>(proceed: () => T) => {
      if (draft && draft.status !== "corrected") {
        setDraft({ ...draft, status: "blocked" });
        return false;
      }
      setDraft(null);
      return proceed();
    },
    [draft]
  );
  const sheet = draft?.sheet ?? narrow;
  const report = (valid: boolean) => {
    if (valid) {
      setDraft((current) =>
        current && current.sheet !== narrow
          ? { sheet: current.sheet, status: "corrected" }
          : null
      );
    } else {
      setDraft({ sheet, status: "held" });
    }
    onValidityChange?.(valid);
  };
  return {
    held: draft !== null && draft.status !== "corrected",
    blocked: draft?.status === "blocked",
    sheet,
    docked: narrow && !sheet,
    floating: !narrow && !sheet,
    report,
    guard,
  };
};

/** Tools share the panel and its draft guard without selecting a Trigger. */
const usePanelSelection = ({
  frame,
  editable,
  byId,
  triggers,
  sheet,
  guard,
  view,
}: {
  frame: RefObject<HTMLDivElement | null>;
  editable: boolean;
  byId: ReadonlyMap<string, FlowNodeData>;
  triggers: AutomationDocument["definition"]["triggers"];
  sheet: boolean;
  guard: ReturnType<typeof usePanelValidity>["guard"];
  view: ReturnType<typeof useFlowViewport>;
}) => {
  const [chosen, setChosen] = useState<
    | string
    | {
        tool: keyof typeof toolTitles;
        opener: HTMLElement | null;
        draft?: NewTriggerDraft["value"];
      }
    | null
  >(null);
  // Selection survives edits; it lapses when its node is gone.
  const lastStart = startNodeId(triggers.at(-1)?.id ?? "", triggers.length);
  const tool = typeof chosen === "object" ? chosen?.tool : undefined;
  // The inspector and sheet remount each other's contents. An uncommitted
  // Trigger belongs to this tool selection, independently of the Save guard.
  const newTrigger: NewTriggerDraft | undefined =
    typeof chosen === "object" && chosen?.tool === "add-trigger"
      ? {
          value: chosen.draft,
          change: (draft) => setChosen({ ...chosen, draft }),
        }
      : undefined;
  // The workspace keeps the flow mounted, but the tool's opener leaves with edit mode.
  if (!editable && tool) {
    setChosen(null);
  }
  const selected =
    typeof chosen === "string" && byId.has(chosen) ? chosen : null;
  const focusPanel = () => {
    requestAnimationFrame(() => {
      frame.current
        ?.querySelector<HTMLElement>(
          ".react-flow__node-toolbar :is(input, [role=combobox], button:not([aria-label=Close]))"
        )
        ?.focus({ preventScroll: true });
    });
  };
  const openTool = (
    name: keyof typeof toolTitles,
    target: HTMLElement | null
  ) =>
    guard(() => {
      setChosen({ tool: name, opener: target });
      if (!sheet) {
        focusPanel();
      }
    });
  const select = (id: string | null) => {
    if (editable && id === graphStartId && !triggers.length) {
      return openTool(
        "settings",
        frame.current?.querySelector<HTMLElement>(".react-flow__node-start") ??
          null
      );
    }
    return guard(() => {
      setChosen(id);
      if (id && !sheet) {
        view.bringIntoView(id);
      }
    });
  };
  const closePanel = () =>
    guard(() => {
      setChosen(null);
      if (typeof chosen === "object") {
        chosen?.opener?.focus({ preventScroll: true });
      } else if (selected) {
        frame.current
          ?.querySelector<HTMLElement>(
            `.react-flow__node[data-id="${CSS.escape(selected)}"]`
          )
          ?.focus({ preventScroll: true });
      }
    });

  const { revealLater } = view;
  const selectInserted = useCallback(
    (id: string) => {
      setChosen(id);
      revealLater(id);
    },
    [revealLater]
  );
  const describePanel = (dragging: boolean, words: FlowWords) => {
    // Undoing the first insertion restores the manual entry under the same graph id.
    const manual = editable && selected === graphStartId && !triggers.length;
    const panel = panelOf(
      tool ? lastStart : selected,
      byId,
      dragging || manual
    );
    if (!panel) {
      return;
    }
    const name = panelTitle(panel.data, words, triggers);
    return {
      ...panel,
      fixed: Boolean(tool),
      title: tool ? toolTitles[tool] : `${name.label}: ${name.title}`,
      key: tool ?? panel.id,
    };
  };
  return {
    describePanel,
    tool,
    newTrigger,
    selected,
    select,
    setChosen,
    openTool,
    closePanel,
    focusPanel,
    selectInserted,
  };
};

const useSelectionFocus = (
  selected: string | null,
  byId: Map<string, FlowNodeData>,
  tool: string | undefined,
  onFocusTarget: DraftProps["onFocusTarget"]
) => {
  const [detailFocus, setDetailFocus] = useState<{
    id: string;
    target: string;
  } | null>(null);
  let target = selected ? focusTarget(byId.get(selected)) : undefined;
  if (tool === "settings") {
    target = "automation";
  }
  if (detailFocus && selected !== detailFocus.id) {
    setDetailFocus(null);
  }
  if (detailFocus && selected === detailFocus.id) {
    ({ target } = detailFocus);
  }
  const lastTarget = useRef<string | undefined>(undefined);
  useEffect(() => {
    if (lastTarget.current !== target) {
      lastTarget.current = target;
      onFocusTarget?.(target);
    }
  }, [target, onFocusTarget]);
  return setDetailFocus;
};

const canvasNodes = ({
  model,
  run,
  drag,
  byId,
  view,
  words,
  triggers,
  diff,
  selected,
  preview,
  editable,
  frozen,
  phone,
  held,
}: {
  model: FlowModel;
  run: FlowRun | undefined;
  drag: ReturnType<typeof useFlowDrag>;
  byId: Map<string, FlowNodeData>;
  view: ReturnType<typeof useFlowViewport>;
  words: FlowWords;
  triggers: AutomationDocument["definition"]["triggers"];
  diff: ReturnType<typeof draftChanges> | null;
  selected: string | null;
  preview: boolean;
  editable: boolean;
  frozen: boolean;
  phone: boolean;
  held: boolean;
}) => {
  const draggedPath = drag.drag ? pathOf(byId.get(drag.drag.id)) : undefined;
  const { choices, paths } = choicePaths(
    model.edges,
    byId,
    view.box,
    words,
    triggers,
    diff?.branches
  );

  const nodes = model.nodes.map((node): FlowNode => {
    const path = pathOf(node.data);
    const carried =
      draggedPath &&
      node.id !== drag.drag?.id &&
      path &&
      within(path, draggedPath);
    const size = view.measured.get(node.id);
    return {
      id: node.id,
      type: node.data.kind,
      data: {
        ...node.data,
        mark: diff?.marks.get(node.id),
        triggers,
        lanes: choices.get(node.id),
      },
      // The focusable group names the incoming path; its article names the Step.
      ariaLabel: paths.get(node.id),
      position:
        drag.draggedAt?.id === node.id
          ? drag.draggedAt.position
          : (view.positions.get(node.id) ?? { x: 0, y: 0 }),
      selected: node.id === selected,
      selectable: !preview && !inert.has(node.data.kind),
      focusable: !preview && !inert.has(node.data.kind),
      draggable: editable && !frozen && !phone && !held && movable(node.data),
      connectable: false,
      className: cn(
        "focus-visible:outline-ring! focus-visible:outline-2! focus-visible:-outline-offset-2",
        carried && "opacity-30"
      ),
      zIndex: drag.draggedAt?.id === node.id ? 10 : 0,
      ...(size ? { measured: size } : {}),
    };
  });
  const edges = model.edges.map((edge): FlowEdge => ({
    id: edge.id,
    source: edge.source,
    target: edge.target,
    type: "flow",
    // Keep shared stems orange at splits and joins without lifting lines above cards.
    zIndex: run && run.edges.get(edge.id) !== "taken" ? -1 : 0,
    selectable: false,
    focusable: false,
    // Lines are drawing only; each card's name says what happened there.
    domAttributes: { "aria-hidden": true },
    ...(edge.sourceHandle ? { sourceHandle: edge.sourceHandle } : {}),
    ...(edge.targetHandle ? { targetHandle: edge.targetHandle } : {}),
    data: {
      choice: choices.has(edge.source),
      label: choices.has(edge.source) ? undefined : edge.label,
      insert: edge.insert,
      plusAt: edge.plusAt,
      quietPlus: edge.quietPlus,
    },
  }));

  return { nodes, edges };
};

const FlowCanvas = ({
  standalone,
  settingsHost,
  initial,
  variant,
  editable,
  saved,
  suggestionPast,
  onFocusTarget,
  onChange,
  onValidityChange,
  facts,
  refs,
  run,
  historyModel,
  frozen,
}: CanvasProps) => {
  const preview = variant === "preview";
  const phone = usePhoneLayout();
  const frame = useRef<HTMLDivElement>(null);
  const history = useFlowHistory(initial, onChange, frozen, suggestionPast);
  const { commit } = history;
  const words = useMemo(() => flowSummaries(facts), [facts]);
  const document = historyModel ? initial : history.document;
  const diff = useMemo(
    () => (saved === undefined ? null : draftChanges(saved, document)),
    [saved, document]
  );
  const editContext = useMemo(() => editContextOf(facts), [facts]);

  const model = useMemo(
    () => historyModel ?? describeFlow(document.definition),
    [historyModel, document.definition]
  );
  const byId = useMemo(
    () => new Map(model.nodes.map((node) => [node.id, node.data])),
    [model]
  );
  const view = useFlowViewport(model, frame, {
    preview,
    editable,
    canEdit: Boolean(onChange),
  });
  // The panel opens beside its card only where the canvas has room for both;
  // a narrow canvas, such as the workspace's beside the conversation, gets the
  // sheet a phone gets.
  const narrow = phone || (view.width > 0 && view.width < sheetBelow);
  const { held, blocked, sheet, docked, floating, report, guard } =
    usePanelValidity(onValidityChange, narrow);

  const { triggers } = document.definition;
  const {
    describePanel,
    tool,
    newTrigger,
    selected,
    select,
    setChosen,
    openTool,
    closePanel,
    focusPanel,
    selectInserted,
  } = usePanelSelection({
    frame,
    editable,
    byId,
    triggers,
    sheet,
    guard,
    view,
  });
  const setDetailFocus = useSelectionFocus(selected, byId, tool, onFocusTarget);
  const drag = useFlowDrag({
    model,
    box: view.box,
    commit,
    onPick: setChosen,
    onMoved: view.revealLater,
  });

  const { nodes, edges } = canvasNodes({
    model,
    run,
    drag,
    byId,
    view,
    words,
    triggers,
    diff,
    selected,
    preview,
    editable,
    frozen,
    phone,
    held,
  });
  const onNodesChange = (changes: NodeChangeset<FlowNode>) => {
    const sizes: { id: string; size: { width: number; height: number } }[] = [];
    for (const change of changes) {
      if (change.type === "position" && change.position && change.dragging) {
        drag.follow(change.id, change.position);
      }
      if (change.type === "dimensions" && change.dimensions) {
        sizes.push({ id: change.id, size: change.dimensions });
      }
    }
    if (sizes.length) {
      view.measure(sizes);
    }
  };

  const [readAt, setReadAt] = useState<InsertPoint>();
  const insert = useCallback(
    (at: InsertPoint, kind: NewStepKind, readEntityId?: string) => {
      let id: string | null = null;
      const ok = commit((current) => {
        const result = insertStep(current, at, kind, {
          ...editContext,
          readEntityId,
        });
        ({ id } = result);
        return result.document;
      });
      if (ok && id) {
        selectInserted(id);
      }
    },
    [commit, editContext, selectInserted]
  );
  const actions = useMemo<FlowActions>(
    () => ({
      editable,
      canInsert: (kind: NewStepKind) => !held && canStart(kind, editContext),
      commit: (update) => guard(() => commit(update)),
      drag: drag.drag,
      insert: (at: InsertPoint, kind: NewStepKind) =>
        guard(() => {
          if (kind === "read_state") {
            setReadAt(at);
          } else {
            insert(at, kind);
          }
        }),
    }),
    [editable, commit, drag.drag, editContext, insert, held, guard]
  );

  const onKeyDown = useFlowKeys({
    enabled: !preview,
    editable,
    opens: (id) => !inert.has(byId.get(id)?.kind ?? "join"),
    selectedPath: selected ? pathOf(byId.get(selected)) : undefined,
    onOpen: (id) => {
      select(id);
      if (!sheet) {
        requestAnimationFrame(() => {
          frame.current
            ?.querySelector<HTMLButtonElement>(
              ".react-flow__node-toolbar button"
            )
            ?.focus({ preventScroll: true });
        });
      }
    },
    onClose: closePanel,
    onDelete: (path) =>
      guard(() => {
        if (commit((doc) => deleteStep(doc, path))) {
          setChosen(null);
        }
      }),
    onUndo: history.undo,
    onRedo: history.redo,
  });

  const panel = describePanel(Boolean(drag.drag), words);
  const panelExtent = usePanelExtent(panel, view, floating && !tool);
  return (
    <FlowWordsContext.Provider value={words}>
      <FlowRunContext.Provider value={run}>
        <FlowActionsContext.Provider value={actions}>
          <ReadDeviceDialog
            at={readAt}
            close={() => setReadAt(undefined)}
            choose={(at, id) => {
              setReadAt(undefined);
              insert(at, "read_state", id);
            }}
          />
          {settingsHost &&
            editable &&
            createPortal(
              <Button
                variant="ghost"
                size="icon-touch"
                aria-label="Automation settings"
                title="Automation settings"
                aria-expanded={tool === "settings"}
                disabled={frozen}
                onClick={(event) => openTool("settings", event.currentTarget)}
              >
                <SettingsIcon aria-hidden />
              </Button>,
              settingsHost
            )}
          {/* The keys this region handles are listed in the canvas's help. */}
          {/* oxlint-disable-next-line jsx-a11y/no-static-element-interactions -- keyboard shortcuts for the canvas's own controls */}
          <Card
            ref={frame}
            data-slot="automation-flow-canvas"
            data-variant={variant}
            onKeyDown={onKeyDown}
            className={cn(
              flowTheme,
              !preview && "h-full min-h-[420px]",
              standalone && "min-h-[376px]"
            )}
            style={preview ? { height: view.previewSize.height } : undefined}
          >
            <ReactFlow<FlowNode, FlowEdge>
              translateExtent={panelExtent}
              nodes={nodes}
              edges={edges}
              nodeTypes={nodeTypes}
              edgeTypes={edgeTypes}
              onNodesChange={onNodesChange}
              onNodeClick={(_, node) =>
                !preview && !inert.has(node.data.kind) && select(node.id)
              }
              onNodeDragStart={drag.handleDragStart}
              onNodeDrag={drag.handleDrag}
              onNodeDragStop={drag.handleDragStop}
              onPaneClick={() => select(null)}
              nodesConnectable={false}
              autoPanOnNodeFocus={false}
              nodeDragThreshold={4}
              elementsSelectable={!preview}
              elevateEdgesOnSelect={!run}
              deleteKeyCode={null}
              forceColorMode="dark"
              minZoom={0.2}
              maxZoom={1.5}
              panOnScroll={!preview}
              zoomOnScroll={!preview}
              zoomOnPinch={!preview}
              zoomOnDoubleClick={!preview}
              preventScrolling={!preview}
              zoomActivationKeyCode="Meta"
              proOptions={{ hideAttribution: true }}
            >
              <Background gap={20} size={1} />
              {!preview && (
                <FlowChrome
                  docked={docked}
                  compact={view.width < 368}
                  onAddTrigger={(opener) => openTool("add-trigger", opener)}
                  editable={editable}
                  phone={sheet}
                  history={history}
                  runningAt={run?.runningAt}
                  onJump={(id) => {
                    view.bringIntoView(id, true);
                    setChosen(id);
                  }}
                />
              )}
              {panel && (
                <FlowPanelHost
                  docked={docked}
                  held={held}
                  editable={editable}
                  phone={sheet}
                  nodeId={panel.id}
                  fixed={panel.fixed}
                  title={panel.title}
                  onClose={closePanel}
                >
                  <FlowPanel
                    // Undo and redo start the panel over: text it held back
                    // belonged to the definition being left.
                    key={`${panel.key}:${history.jumps}`}
                    tool={tool}
                    newTrigger={newTrigger}
                    data={panel.data}
                    document={document}
                    refs={refs}
                    editable={editable}
                    editContext={editContext}
                    commit={commit}
                    run={run?.nodes.get(panel.id)}
                    onInserted={(id) => {
                      selectInserted(id);
                      if (!sheet) {
                        focusPanel();
                      }
                    }}
                    onBranchFocus={(target) =>
                      setDetailFocus({ id: panel.id, target })
                    }
                    onValidityChange={report}
                    onClose={closePanel}
                  />
                  <DraftRecovery
                    blocked={blocked}
                    undo={history.undo}
                    hasEdits={history.edits > 0}
                  />
                </FlowPanelHost>
              )}
            </ReactFlow>
            {preview && view.previewSize.cut && (
              <div
                aria-hidden
                className="from-background pointer-events-none absolute inset-x-0 bottom-0 flex h-24 items-end justify-center bg-gradient-to-t to-transparent pb-3"
              >
                <span className="text-caption text-muted-foreground">
                  Drag to see more, or open in Automations
                </span>
              </div>
            )}
          </Card>
        </FlowActionsContext.Provider>
      </FlowRunContext.Provider>
    </FlowWordsContext.Provider>
  );
};

/** Render a preview's canvas only once it comes near the screen. */
const useNearScreen = (enabled: boolean) => {
  const element = useRef<HTMLDivElement>(null);
  const [near, setNear] = useState(
    () => !enabled || typeof IntersectionObserver === "undefined"
  );
  useEffect(() => {
    const target = element.current;
    if (near || !target) {
      return;
    }
    const observer = new IntersectionObserver(
      (entries) => {
        if (entries.some((entry) => entry.isIntersecting)) {
          setNear(true);
          observer.disconnect();
        }
      },
      { rootMargin: "400px" }
    );
    observer.observe(target);
    return () => observer.disconnect();
  }, [near]);
  return [element, near] as const;
};

/**
 * The definition to draw, validated, and the Run laid over it. A Run waits
 * for the household's zone rather than show times in the wrong one.
 */
const useDrawnFlow = (
  document: AutomationDocument,
  historyEntry: AutomationHistoryEntry | undefined,
  documentRevision: number | undefined,
  facts: FlowFacts,
  near: boolean
) => {
  const household = useHouseholdTime();
  const minute = useMinuteClock();
  // Active Runs refresh faster than the minute clock. Sample once per
  // refresh so unrelated renders don't change the elapsed time.
  const [sample, setSample] = useState(minute);
  const active =
    historyEntry?.kind === "run" && historyEntry.run.status === "running"
      ? historyEntry
      : undefined;
  useEffect(() => {
    if (!active) {
      return;
    }
    const frame = requestAnimationFrame(() => setSample(Date.now()));
    return () => cancelAnimationFrame(frame);
  }, [active]);
  const now = active ? Math.max(sample, minute) : minute;
  const { drawn, valid } = useMemo(() => {
    const picked = drawnDocument(document, historyEntry, documentRevision);
    if (!picked.validate) {
      return { drawn: picked, valid: picked.document };
    }
    try {
      return {
        drawn: picked,
        valid: readAutomationDocument(picked.document.source),
      };
    } catch {
      return { drawn: picked, valid: null };
    }
  }, [document, historyEntry, documentRevision]);
  const refs = useMemo(
    () => flowReferences(facts, valid ?? drawn.document),
    [facts, valid, drawn]
  );
  const historyModel = useMemo(
    () =>
      near && valid && historyEntry
        ? describeFlow(valid.definition, { stepsOmitted: drawn.stepsOmitted })
        : undefined,
    [near, valid, historyEntry, drawn.stepsOmitted]
  );
  const runPending = Boolean(historyEntry) && household.status === "loading";
  const run = useMemo(
    () =>
      historyModel && historyEntry && !runPending
        ? describeFlowRun(historyModel, historyEntry, {
            refs,
            now: new Date(now),
            zone: household.zone,
          })
        : undefined,
    [historyModel, historyEntry, runPending, refs, now, household.zone]
  );
  return {
    valid,
    refs,
    run,
    runPending,
    historyModel,
    deviceTime: household.status === "fallback",
  };
};

/**
 * An Automation drawn on a React Flow canvas: read in a conversation, viewed
 * and edited or shown with a selected Run on
 * the Automation page. Every edit goes through the definition, so an invalid
 * change is refused with the reason and the drawing stays as it was.
 */
export const AutomationFlow = ({
  settingsHost,
  document,
  variant,
  mode = "view",
  onChange,
  onValidityChange,
  historyEntry,
  documentRevision,
  headingLevel = 3,
  showHeading = false,
  className,
  runControls,
  frozen = false,
  saved,
  suggestionPast,
  onFocusTarget,
}: AutomationFlowProps) => {
  const headingId = useId();
  const [localActions, setLocalActions] = useState<HTMLDivElement | null>(null);
  const Heading = `h${headingLevel}` as const;
  const facts = useFlowFacts();
  const [nearRef, near] = useNearScreen(variant === "preview");
  const { valid, refs, run, runPending, historyModel, deviceTime } =
    useDrawnFlow(document, historyEntry, documentRevision, facts, near);
  const editable =
    variant === "panel" &&
    mode === "edit" &&
    !historyEntry &&
    Boolean(onChange);

  if (!valid) {
    return (
      <section aria-label="Automation" className={className}>
        <p role="alert" className="text-label text-destructive">
          This Automation cannot be shown.
        </p>
      </section>
    );
  }
  // A read-only drawing follows its document; an editor keeps its own history.
  // A preview also starts over once names arrive, so it re-sizes to them.
  const canvasKey = onChange
    ? "editor"
    : `${valid.source}:${variant === "preview" ? facts.entities.length > 0 : ""}`;
  return (
    <section
      aria-labelledby={headingId}
      data-slot="automation-flow"
      className={cn(
        "min-w-0",
        variant !== "preview" && "flex h-full flex-col",
        className
      )}
    >
      <div className="flex items-center justify-between gap-2">
        <Heading
          id={headingId}
          className={
            showHeading
              ? "text-title m-0 mb-3 min-w-0 [overflow-wrap:anywhere]"
              : "sr-only"
          }
        >
          {valid.definition.name}
        </Heading>
        {editable && settingsHost === undefined && (
          <div ref={setLocalActions} className="ms-auto" />
        )}
      </div>
      <RunSummary
        run={run}
        pending={runPending}
        deviceTime={deviceTime}
        controls={runControls}
      />
      <div ref={nearRef} className="min-h-0 flex-1">
        {near ? (
          <ReactFlowProvider key={canvasKey}>
            <FlowCanvas
              standalone={editable && settingsHost === undefined}
              settingsHost={settingsHost ?? localActions}
              initial={valid}
              saved={saved}
              suggestionPast={suggestionPast}
              onFocusTarget={onFocusTarget}
              variant={variant}
              editable={editable}
              onChange={onChange}
              onValidityChange={onValidityChange}
              facts={facts}
              refs={refs}
              run={run}
              historyModel={historyModel}
              frozen={frozen}
            />
          </ReactFlowProvider>
        ) : (
          <Card
            className="border-gray-4 bg-background p-0"
            style={{ height: Math.min(previewMaxHeight, 240) }}
          />
        )}
      </div>
    </section>
  );
};
