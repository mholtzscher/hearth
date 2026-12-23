import {
  BaseEdge,
  EdgeLabelRenderer,
  getSmoothStepPath,
  Handle,
  Position,
} from "@xyflow/react";
import type { Edge, EdgeProps, Node, NodeProps } from "@xyflow/react";
import {
  BellIcon,
  BracesIcon,
  ClockIcon,
  CodeIcon,
  FilterIcon,
  GitBranchIcon,
  PlayIcon,
  PlusIcon,
  SplitIcon,
  WorkflowIcon,
  ZapIcon,
} from "lucide-react";
import type { LucideIcon } from "lucide-react";
import { createContext, useContext } from "react";
import type { ReactElement, ReactNode } from "react";

import type { JsonPath } from "../../../api/automation-json";
import type { AutomationStep, AutomationTrigger } from "../../../api/types";
import { Card } from "../../../components/card";
import {
  Menu,
  MenuContent,
  MenuItem,
  MenuTrigger,
} from "../../../components/menu";
import { cn } from "../../../lib/utils";
import { kindLabel } from "../step-label";
import { setField } from "./flow-edits";
import type { NewStepKind } from "./flow-edits";
import { DurationInput, LazyInput } from "./flow-fields";
import type { FlowNodeData, InsertPoint } from "./flow-model";
import type { FlowRun, FlowRunNode } from "./flow-run";
import type { FlowSummary, FlowWords } from "./flow-summaries";
import type { Commit } from "./use-flow-history";

export interface ChoiceLane {
  mark?: string;
  parts?: FlowSummary["parts"];
  target: string;
  label: string;
  offset: number;
  code?: boolean;
}

export type FlowNode = Node<
  FlowNodeData & {
    triggers?: readonly AutomationTrigger[];
    lanes?: ChoiceLane[];
    mark?: "Changed" | "Added";
  }
>;
export type FlowEdge = Edge<{
  label?: string;
  choice?: boolean;
  insert?: InsertPoint;
  plusAt?: "source" | "target";
  quietPlus?: boolean;
}>;

/** A drag in progress: which drops would change the plan, and the one under the pointer. */
export interface FlowDrag {
  id: string;
  targets: ReadonlySet<string>;
  active: string | null;
}

/** What nodes and edges can ask of the editor without prop drilling through React Flow. */
export interface FlowActions {
  editable: boolean;
  /** Whether a new Step of this kind can be added yet. */
  canInsert: (kind: NewStepKind) => boolean;
  insert: (at: InsertPoint, kind: NewStepKind) => void;
  commit: Commit;
  drag: FlowDrag | null;
}

/** Without a provider the canvas is read-only and changes nothing. */
const readOnly: FlowActions = {
  editable: false,
  canInsert: () => false,
  insert: (at) => {
    throw new Error(`No editor to insert at ${at.path.join("/")}`);
  },
  commit: () => false,
  drag: null,
};

export const FlowActionsContext = createContext<FlowActions>(readOnly);

export const FlowWordsContext = createContext<FlowWords | null>(null);

export const useFlowWords = () => {
  const words = useContext(FlowWordsContext);
  if (!words) {
    throw new Error("FlowWordsContext is missing");
  }
  return words;
};

/** The Run drawn on the canvas, if any. */
export const FlowRunContext = createContext<FlowRun | undefined>(undefined);

const useRunNode = (id: string): FlowRunNode | undefined =>
  useContext(FlowRunContext)?.nodes.get(id);

const toneText: Record<string, string> = {
  ok: "text-gray-9",
  info: "text-info",
  neutral: "text-muted-foreground",
  warn: "text-warning",
  error: "text-destructive",
};
const toneDot: Record<string, string> = {
  ok: "bg-success",
  info: "bg-info",
  neutral: "bg-gray-6",
  warn: "bg-warning",
  error: "bg-destructive",
};

/** The one line a Run adds to a card, with its 6px tone dot. */
const RunLine = ({ line }: { line: NonNullable<FlowRunNode["line"]> }) => (
  <p
    data-slot="flow-run-line"
    className={cn(
      "text-caption col-start-2 mt-1 flex items-start gap-1.5",
      toneText[line.tone]
    )}
  >
    <span
      aria-hidden
      className={cn(
        "mt-[7px] size-1.5 shrink-0 rounded-full",
        toneDot[line.tone],
        line.pending && "motion-safe:animate-pulse"
      )}
    />
    <span>{line.text}</span>
  </p>
);

/** A colour and icon per kind, so a long plan scans by shape. */
export const kindLook: Record<
  AutomationStep["kind"] | "start" | "admission",
  { icon: LucideIcon; tone: string }
> = {
  start: { icon: PlayIcon, tone: "text-success bg-success/12" },
  admission: { icon: FilterIcon, tone: "text-warning bg-warning/12" },
  command: { icon: ZapIcon, tone: "text-orange bg-orange/12" },
  delay: { icon: ClockIcon, tone: "text-info bg-info/12" },
  notification: { icon: BellIcon, tone: "text-chart-3 bg-chart-3/12" },
  function: { icon: CodeIcon, tone: "text-gray-8 bg-gray-3" },
  sub_automation: { icon: WorkflowIcon, tone: "text-chart-7 bg-chart-7/12" },
  set_variables: { icon: BracesIcon, tone: "text-gray-8 bg-gray-3" },
  read_state: { icon: BracesIcon, tone: "text-gray-8 bg-gray-3" },
  if: { icon: GitBranchIcon, tone: "text-violet-text bg-violet-soft" },
  choose: { icon: SplitIcon, tone: "text-violet-text bg-violet-soft" },
};

export const cardIdentity = (
  data: FlowNodeData,
  words: FlowWords,
  triggers: readonly AutomationTrigger[],
  canvas = false
):
  | { kind: keyof typeof kindLook; label: string; summary: FlowSummary }
  | undefined => {
  switch (data.kind) {
    case "start": {
      return {
        kind: data.kind,
        label: "When",
        summary: data.trigger
          ? words.triggerCard(data.trigger, canvas)
          : { subject: "Only when started by hand or by another Automation" },
      };
    }
    case "admission": {
      return {
        kind: data.kind,
        label: "Only if",
        summary: words.conditionCard(
          data.condition,
          data.path,
          triggers,
          canvas
        ),
      };
    }
    case "step":
    case "check": {
      const { step } = data;
      return {
        kind: step.kind,
        label: kindLabel[step.kind],
        summary:
          step.kind === "if"
            ? words.conditionCard(
                step.conditions,
                [...data.path, "conditions"],
                triggers,
                canvas
              )
            : words.stepCard(step),
      };
    }
    default: {
      return undefined;
    }
  }
};

/** Lines come only from the definition, so the connection points stay hidden. */
const hidden = { opacity: 0, pointerEvents: "none" } as const;

const Handles = ({ side }: { side?: "left" | "right" }) => (
  <>
    <Handle
      type="target"
      position={Position.Top}
      isConnectable={false}
      style={hidden}
    />
    <Handle
      type="source"
      position={Position.Bottom}
      isConnectable={false}
      style={hidden}
    />
    {side === "right" && (
      <Handle
        id="right"
        type="source"
        position={Position.Right}
        isConnectable={false}
        style={hidden}
      />
    )}
    {side === "left" && (
      <Handle
        id="left"
        type="target"
        position={Position.Left}
        isConnectable={false}
        style={hidden}
      />
    )}
  </>
);

const runBorder: Partial<Record<string, string>> = {
  failed: "border-destructive/60",
  running: "border-info/60",
  interrupted: "border-warning/60",
};

const cardClass = ({
  dim,
  state,
  selected,
  dragging,
}: {
  dim: boolean;
  state: string | undefined;
  selected: boolean;
  dragging: boolean;
}) =>
  cn(
    "text-label relative grid w-[280px] grid-cols-[28px_minmax(0,1fr)] gap-x-2.5 px-3 py-2.5 [overflow-wrap:anywhere] whitespace-normal transition-[border-color,box-shadow,transform]",
    dim
      ? "border-gray-4 text-muted-foreground border-dashed bg-transparent"
      : "bg-card border-gray-4",
    state && runBorder[state],
    selected && "border-violet shadow-[0_0_0_1px_var(--violet)]",
    dragging && "rotate-1 opacity-70 shadow-[0_18px_40px_#000c]"
  );

const cardName = (
  caption: string,
  summary: FlowSummary,
  run: FlowRunNode | undefined
) => {
  const spoken = run?.line?.text ?? run?.outcome;
  const name = [summary.subject, summary.detail, spoken]
    .filter(Boolean)
    .join(", ");
  return `${caption}: ${name}`;
};

const NodeCard = ({
  id,
  data,
  selected,
  dragging,
  editor,
}: {
  /** The flow node id, for the Run drawn on it. */
  id: string;
  data: FlowNode["data"];
  selected: boolean;
  dragging?: boolean;
  /** Shown in place of the text while the card is selected for editing. */
  editor?: ReactNode;
}) => {
  const run = useRunNode(id);
  const identity = cardIdentity(
    data,
    useFlowWords(),
    data.triggers ?? [],
    true
  );
  if (!identity) {
    return null;
  }
  const { kind: look, label, summary } = identity;
  const { icon: Icon, tone } = kindLook[look];
  const dim = run?.state === "not-reached";
  const name = cardName(label, summary, run);
  return (
    <Card
      render={
        <article
          data-slot="flow-node"
          data-kind={look}
          data-node-id={id}
          // Synthetic ids start with "#" (graph-model); only Steps get the marker.
          data-automation-step-id={id.startsWith("#") ? undefined : id}
          data-state={run?.state ?? "planned"}
          aria-label={name}
        />
      }
      size="compact"
      className={cardClass({
        dim,
        state: run?.state,
        selected,
        dragging: Boolean(dragging),
      })}
    >
      <Handles side={data.kind === "admission" ? "right" : undefined} />
      <span
        aria-hidden
        className={cn(
          "mt-0.5 flex size-7 items-center justify-center rounded-md",
          tone
        )}
      >
        <Icon className="size-4" />
      </span>
      <div>
        <p className="text-caption text-muted-foreground">
          {label}
          {data.mark && (
            <strong
              className={
                data.mark === "Added" ? "text-success" : "text-violet-text"
              }
            >
              {" "}
              · {data.mark}
            </strong>
          )}
        </p>
        {!(editor && look === "delay") && (
          <p
            className={cn(
              !dim && "text-foreground",
              summary.code && "font-mono whitespace-pre-wrap"
            )}
          >
            {summary.subject}
          </p>
        )}
        {editor ??
          (summary.detail && (
            <p
              className={cn(
                "text-caption text-muted-foreground",
                look === "notification" && "line-clamp-2"
              )}
            >
              {summary.detail}
            </p>
          ))}
      </div>
      {run?.line && <RunLine line={run.line} />}
    </Card>
  );
};

const EntryNode = ({ id, data, selected }: NodeProps<FlowNode>) => (
  <NodeCard id={id} data={data} selected={selected} />
);

/** The fields a selected Wait or Message edits right on its card. */
const InlineEditor = ({
  step,
  path,
}: {
  step: AutomationStep;
  path: JsonPath;
}) => {
  const { commit } = useContext(FlowActionsContext);
  const set = (key: string, value: unknown) =>
    commit((doc) => setField(doc, [...path, key], value));
  if (step.kind === "delay") {
    return (
      <DurationInput
        className="nodrag mt-1"
        ms={step.duration_ms}
        onCommit={(ms) => set("duration_ms", ms)}
      />
    );
  }
  if (step.kind === "notification" && step.message !== undefined) {
    return (
      <LazyInput
        multiline
        aria-label="Message"
        className="nodrag mt-1 min-h-16 w-full"
        value={step.message}
        onCommit={(value) => set("message", value)}
      />
    );
  }
  return null;
};

const StepNode = ({ id, data, selected, dragging }: NodeProps<FlowNode>) => {
  const { editable } = useContext(FlowActionsContext);
  if (data.kind !== "step") {
    return null;
  }
  const inline =
    editable &&
    selected &&
    !dragging &&
    (data.step.kind === "delay" ||
      (data.step.kind === "notification" && data.step.message !== undefined));
  return (
    <NodeCard
      id={id}
      data={data}
      selected={selected}
      dragging={dragging}
      editor={
        inline ? <InlineEditor step={data.step} path={data.path} /> : undefined
      }
    />
  );
};

const choiceLabel = ({ label, mark, parts }: ChoiceLane) => {
  if (!parts) {
    return label;
  }
  let depth = 0;
  return (
    <>
      {mark && `${mark} · `}
      {parts.map(({ part, text }, index) => {
        if (typeof part === "string") {
          if (part === "(") {
            depth += 1;
          } else if (part === ")") {
            depth -= 1;
          }
          return text;
        }
        if ("keyword" in part) {
          const { keyword } = part;
          const operator = keyword === "and" || keyword === "or";
          return (
            <span
              key={index}
              className={keyword === "or" && depth === 0 ? "block" : undefined}
            >
              <span
                data-slot="flow-choice-keyword"
                className={cn(
                  "text-caption font-semibold uppercase",
                  operator
                    ? "text-violet-text bg-violet-soft rounded px-1"
                    : "text-success"
                )}
              >
                {text}
              </span>
            </span>
          );
        }
        if ("entity" in part) {
          return (
            <span key={index} className="font-medium">
              {text}
            </span>
          );
        }
        return text;
      })}
    </>
  );
};

const CheckNode = ({ id, data, selected, dragging }: NodeProps<FlowNode>) => {
  const card = (
    <NodeCard id={id} data={data} selected={selected} dragging={dragging} />
  );
  if (!data.lanes) {
    return card;
  }
  // Share the 144px fork gap with the bend and drop targets. React Flow
  // measures only the excess height, moving every lane down together.
  return (
    <div className="flow-root">
      {card}
      <div className="pointer-events-none -mb-[144px] grid min-h-[144px] place-items-center py-10">
        {data.lanes.map((lane) => (
          <span
            key={lane.target}
            data-slot="flow-choice-label"
            className={cn(
              "text-caption text-gray-9 bg-background col-start-1 row-start-1 w-[240px] text-center [overflow-wrap:anywhere] whitespace-normal",
              lane.code && "font-mono"
            )}
            style={{ transform: `translateX(${lane.offset}px)` }}
          >
            {choiceLabel(lane)}
          </span>
        ))}
      </div>
    </div>
  );
};

const JoinNode = () => (
  <div
    aria-hidden
    className="bg-gray-5 size-2.5 rounded-full"
    data-slot="flow-join"
  >
    <Handles />
  </div>
);

const noopWords: Partial<Record<string, string>> = {
  else: "No: continue. Add Step",
  default: "Otherwise: continue. Add Step",
};

/** An empty side: the Automation continues to the next Step. Pressing it adds a Step. */
const NoopNode = ({ data }: NodeProps<FlowNode>) => {
  const { editable } = useContext(FlowActionsContext);
  if (data.kind !== "noop") {
    return null;
  }
  const card = (
    <Card
      size="compact"
      data-slot="flow-noop"
      className={cn(
        "text-caption text-gray-7 border-gray-5 grid w-[180px] justify-items-center border-dashed bg-transparent px-3 py-2 text-center",
        editable &&
          "group-hover/noop:border-violet group-hover/noop:text-violet-text group-data-open/noop:border-violet group-data-open/noop:text-violet-text transition-colors"
      )}
    >
      <span>Continue</span>
      {editable && (
        <span className="text-muted-foreground group-hover/noop:text-violet-text/80">
          + add Step
        </span>
      )}
    </Card>
  );
  return (
    <>
      <Handles />
      {editable ? (
        <InsertMenu
          at={data.insert}
          trigger={
            <MenuTrigger
              aria-label={noopWords[data.side] ?? "Add a Step here"}
              data-flow-insert=""
              className="group/noop nodrag rounded-card focus-visible:outline-ring cursor-pointer focus-visible:outline-2 focus-visible:outline-offset-2"
            >
              {card}
            </MenuTrigger>
          }
        />
      ) : (
        card
      )}
    </>
  );
};

const terminalWords: Partial<Record<FlowNodeData["kind"], FlowSummary>> = {
  stop: { subject: "Skip automation" },
  end: { subject: "End" },
  omitted: {
    subject: "No steps ran",
    detail:
      "History saved only the triggers and the Only if check for this version.",
  },
};

/** End, the Only if's No path, or an old Skip's missing Steps. */
const TerminalNode = ({ id, data, selected }: NodeProps<FlowNode>) => {
  const run = useRunNode(id);
  const { subject, detail } = terminalWords[data.kind] ?? { subject: "End" };
  return (
    <article
      data-slot="flow-terminal"
      data-node-id={id}
      data-state={run?.state ?? "planned"}
      aria-label={[subject, detail, run?.outcome].filter(Boolean).join(", ")}
      className={cn(
        "text-label text-muted-foreground border-gray-4 bg-card rounded-full border px-4 py-1.5 text-center",
        data.kind === "omitted" ? "rounded-card w-[280px]" : "w-[140px]",
        run?.state === "not-reached" && "border-dashed bg-transparent",
        selected && "border-violet"
      )}
    >
      <Handles side={data.kind === "stop" ? "left" : undefined} />
      {subject}
      {detail && <p className="text-caption">{detail}</p>}
    </article>
  );
};

export const nodeTypes = {
  noop: NoopNode,
  start: EntryNode,
  admission: EntryNode,
  step: StepNode,
  check: CheckNode,
  join: JoinNode,
  stop: TerminalNode,
  end: TerminalNode,
  omitted: TerminalNode,
};

const menu: { kind: NewStepKind; label: string; hint: string }[] = [
  { kind: "command", label: "Action", hint: "Control a device" },
  { kind: "delay", label: "Wait", hint: "Pause for a while" },
  { kind: "notification", label: "Message", hint: "Tell someone" },
  { kind: "read_state", label: "Read state", hint: "Read a device" },
  {
    kind: "set_variables",
    label: "Set variables",
    hint: "Keep values for this Run",
  },
  { kind: "if", label: "Check", hint: "Yes or no" },
  { kind: "choose", label: "Choose", hint: "One of several ways" },
];

const InsertMenu = ({
  at,
  trigger,
}: {
  at: InsertPoint;
  trigger: ReactElement;
}) => {
  const { insert, canInsert } = useContext(FlowActionsContext);
  return (
    <Menu>
      {trigger}
      <MenuContent
        aria-label="Add a Step"
        className="nodrag nopan nowheel pointer-events-auto w-[min(220px,calc(100vw-24px))]"
        align="center"
      >
        {menu.map((item) => {
          const { icon: Icon, tone } = kindLook[item.kind];
          return (
            <MenuItem
              key={item.kind}
              label={item.label}
              disabled={!canInsert(item.kind)}
              onSelect={() => insert(at, item.kind)}
            >
              <span
                aria-hidden
                className={cn(
                  "flex size-7 shrink-0 items-center justify-center rounded-md",
                  tone
                )}
              >
                <Icon className="size-4" />
              </span>
              <span className="grid">
                <span>{item.label}</span>
                <span className="text-caption text-muted-foreground">
                  {item.hint}
                </span>
              </span>
            </MenuItem>
          );
        })}
      </MenuContent>
    </Menu>
  );
};

const InsertButton = ({ at }: { at: InsertPoint }) => (
  <InsertMenu
    at={at}
    trigger={
      <MenuTrigger
        aria-label="Add a Step here"
        data-flow-insert=""
        className="nodrag nopan bg-gray-2 border-gray-5 text-muted-foreground hover:border-violet hover:text-violet-text data-open:border-violet data-open:text-violet-text pointer-events-auto flex size-5 cursor-pointer items-center justify-center rounded-full border transition-colors"
      >
        <PlusIcon className="size-3" />
      </MenuTrigger>
    }
  />
);

/** Where a drop would land; it lights up while the dragged card is over it. */
const DropZone = ({ active }: { active: boolean }) => (
  <div
    data-slot="flow-drop"
    data-active={active}
    className={cn(
      "text-caption pointer-events-none flex h-6 w-24 items-center justify-center rounded-full border border-dashed transition-all",
      active
        ? "border-violet bg-violet-soft text-violet-text w-32 scale-110 border-solid"
        : "border-gray-6 bg-gray-2 text-muted-foreground"
    )}
  >
    {active ? "Drop here" : "Move here"}
  </div>
);

/** The path a Run took is orange; lines it didn't take recede. */
const edgeStyle = (dropping: boolean, run: string | undefined) => {
  if (dropping) {
    return { stroke: "var(--violet)", strokeWidth: 2 };
  }
  if (run === "taken") {
    return { stroke: "var(--orange)", strokeWidth: 1.5 };
  }
  return run === "not-taken" ? { stroke: "var(--gray-4)" } : {};
};

/**
 * A smooth-step connector. A side's label sits beside the line just after it
 * leaves the check; the `+` sits on the line next to the card it inserts
 * beside, and becomes a drop zone while a card is dragged.
 */
const edgeGeometry = ({
  sourceX,
  sourceY,
  targetX,
  targetY,
  sourcePosition,
  targetPosition,
  data,
}: EdgeProps<FlowEdge>) => {
  const [path, , centerY] = getSmoothStepPath({
    sourceX,
    sourceY,
    targetX,
    targetY,
    sourcePosition,
    targetPosition,
    borderRadius: 8,
    // Lines into a rejoin turn just above it, below every card of every
    // side; the default midpoint can fall level with a taller side's cards.
    ...(data?.plusAt === "source" ? { centerY: targetY - 22 } : {}),
    ...(data?.choice ? { centerY: sourceY + 24 } : {}),
  });
  const bend = Math.abs(sourceX - targetX) > 1;
  const sideways = sourcePosition === Position.Right;
  const labelX = sideways ? (sourceX + targetX) / 2 - 8 : targetX + 14;
  let labelY = bend ? centerY + 4 : sourceY + 4;
  if (sideways) {
    labelY = sourceY - 22;
  }
  const plus =
    data?.plusAt === "source"
      ? { x: sourceX, y: sourceY + 16 }
      : { x: targetX, y: targetY - 16 };
  return { path, labelX, labelY, plus };
};

const FlowEdgeView = (props: EdgeProps<FlowEdge>) => {
  const { id, data, markerEnd } = props;
  const { editable, drag } = useContext(FlowActionsContext);
  const { path, labelX, labelY, plus } = edgeGeometry(props);
  const droppable = drag?.targets.has(id) ?? false;
  const runPath = useContext(FlowRunContext)?.edges.get(id);
  return (
    <>
      <BaseEdge
        id={id}
        path={path}
        markerEnd={markerEnd}
        data-run={runPath}
        style={edgeStyle(drag?.active === id, runPath)}
      />
      <EdgeLabelRenderer>
        {data?.label && (
          <div
            className="text-caption text-muted-foreground pointer-events-none absolute"
            style={{ transform: `translate(${labelX}px, ${labelY}px)` }}
          >
            {data.label}
          </div>
        )}
        {editable && data?.insert && (drag ? droppable : !data.quietPlus) && (
          <div
            className="absolute"
            style={{
              // Above a card being dragged over it, which React Flow lifts to 1000.
              zIndex: 3000,
              transform: `translate(-50%, -50%) translate(${plus.x}px, ${plus.y}px)`,
            }}
          >
            {drag ? (
              <DropZone active={drag.active === id} />
            ) : (
              <InsertButton at={data.insert} />
            )}
          </div>
        )}
      </EdgeLabelRenderer>
    </>
  );
};

export const edgeTypes = { flow: FlowEdgeView };

/** Where each edge's `+` sits in flow coordinates, for finding the drop under the pointer. */
export const plusPoint = (
  edge: { source: string; target: string; plusAt?: "source" | "target" },
  box: (id: string) => { x: number; y: number; width: number; height: number }
) => {
  if (edge.plusAt === "source") {
    const source = box(edge.source);
    return { x: source.x + source.width / 2, y: source.y + source.height + 16 };
  }
  const target = box(edge.target);
  return { x: target.x + target.width / 2, y: target.y - 16 };
};
