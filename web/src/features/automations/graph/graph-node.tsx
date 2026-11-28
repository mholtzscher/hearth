import { useId } from "react";
import type { ReactNode } from "react";

import { Card } from "../../../components/card";
import { DetailsSurface } from "../../../components/details-surface";
import { cn } from "../../../lib/utils";
import { StatusDot } from "../../views/controls/status-dot";

/**
 * What a node does, told apart by its kind label. Data Steps (`set_variables`,
 * `read_state`) are internal bookkeeping and sit quieter: an outline without
 * the card surface, in muted text. Stop and End are short terminal marks.
 */
export type GraphNodeKind =
  | "start"
  | "check"
  | "action"
  | "wait"
  | "message"
  | "automation"
  | "data"
  | "stop"
  | "end";

/**
 * `planned` in a plan; a Run view records what its history entry established.
 * Nodes the entry did not reach (`not-reached`, `upcoming`) sit quieter.
 */
export type GraphNodeState =
  | "planned"
  | "done"
  | "failed"
  | "running"
  | "interrupted"
  | "skipped"
  | "not-reached"
  | "upcoming";

/** The status tone: a 6px dot, and the words' color for warn and error (DESIGN.md, Card frame). */
export type GraphNodeTone = "ok" | "error" | "warn" | "info" | "neutral";

/** The one line a Run adds to a card, such as "Failed: the device was unavailable". */
export interface GraphNodeStatus {
  tone: GraphNodeTone;
  words: ReactNode;
  /** Still awaiting an outcome: the dot breathes (Pending). */
  pending?: boolean;
}

/** What a reached card opens when pressed: the evidence its card leaves out. */
export interface GraphNodeDetails {
  /** The press target's accessible name, such as "Details: Turn on Lamp power". */
  label: string;
  /** Under the details heading: what the details are about. */
  description: ReactNode;
  content: ReactNode;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

/**
 * The ids of the parts that name a node: its label, text and status line. A
 * fork names its sides with these rather than the whole card, whose details
 * button would otherwise read into the name.
 */
export const nodeNameIds = (id: string) => ({
  label: `${id}-label`,
  text: `${id}-text`,
  status: `${id}-status`,
});

const toneWords: Record<GraphNodeTone, string> = {
  ok: "text-gray-9",
  info: "text-gray-9",
  neutral: "text-muted-foreground",
  warn: "text-warning",
  error: "text-destructive",
};

interface GraphNodeProps {
  kind: GraphNodeKind;
  /** The kind label above the text, such as "Action" or "When". */
  label?: ReactNode;
  /** What the node does. Long text wraps. */
  children: ReactNode;
  /** The definition id this node stands for: a Step id, or a `#` id for start, stop and end. */
  nodeId?: string;
  /** Recorded as `data-state` for state styling. */
  state?: GraphNodeState;
  /** The one line a Run adds below the text, when it has something to tell. */
  status?: GraphNodeStatus;
  /**
   * The outcome in words for assistive technology when the card shows no line,
   * such as "done" or "not reached".
   */
  outcome?: string;
  /** Run details the whole card opens; links inside stay separately pressable. */
  details?: GraphNodeDetails;
  /** Lets a fork name its sides after this node. */
  id?: string;
  /** A control at the top end of the card, such as Open; it sits above the details target. */
  action?: ReactNode;
  /** Secondary lines after the text, outside the node's name, such as a folded check's sides. */
  more?: ReactNode;
  className?: string;
}

const cardClasses = (
  kind: GraphNodeKind,
  quiet: boolean,
  pressable: boolean,
  className: string | undefined
) =>
  cn(
    "group/node w-full max-w-[280px] [overflow-wrap:anywhere]",
    (kind === "data" || quiet) && "bg-transparent",
    (kind === "stop" || kind === "end") &&
      "w-auto min-w-[120px] px-4 py-2 text-center",
    pressable &&
      "data-[selected=true]:border-gray-6 pointer-fine:has-[[data-slot=graph-node-details]:hover]:border-gray-5 relative transition-colors",
    className
  );

/** One box of the Automation graph: a named article, not a control. */
export const GraphNode = ({
  kind,
  label,
  children,
  nodeId,
  state = "planned",
  status,
  outcome,
  details,
  id,
  action,
  more,
  className,
}: GraphNodeProps) => {
  const generated = useId();
  const names = nodeNameIds(id ?? generated);
  const labelId = names.label;
  const textId = names.text;
  const statusId = names.status;
  const terminal = kind === "stop" || kind === "end";
  const quiet = state === "not-reached";
  const spoken = outcome && !status ? outcome : undefined;
  const handleDetailsChange = (open: boolean) => details?.onOpenChange(open);
  return (
    <Card
      asChild
      size="compact"
      className={cardClasses(kind, quiet, Boolean(details), className)}
    >
      <article
        id={id}
        data-slot="graph-node"
        data-kind={kind}
        data-state={state}
        data-node-id={nodeId}
        data-selected={details ? details.open : undefined}
        aria-labelledby={[
          label ? labelId : undefined,
          textId,
          status ? statusId : undefined,
        ]
          .filter(Boolean)
          .join(" ")}
      >
        {details && (
          <DetailsSurface
            open={details.open}
            onOpenChange={handleDetailsChange}
            align="center"
            title="Run details"
            description={details.description}
            trigger={
              // One press target covers the card, as a dashboard library card's
              // link does; links in the text sit above it.
              <button
                type="button"
                data-slot="graph-node-details"
                aria-label={details.label}
                aria-expanded={details.open}
                className="rounded-card focus-visible:outline-ring absolute inset-0 cursor-pointer outline-none focus-visible:outline-2 focus-visible:outline-offset-3 focus-visible:outline-solid"
              />
            }
          >
            {details.content}
          </DetailsSurface>
        )}
        {action && (
          <div
            data-slot="graph-node-action"
            className="relative z-10 float-end ms-2 -me-1 -mt-1"
          >
            {action}
          </div>
        )}
        {label && (
          <p
            id={labelId}
            data-slot="graph-node-label"
            className="text-caption text-muted-foreground m-0"
          >
            {label}
          </p>
        )}
        <div
          id={textId}
          data-slot="graph-node-text"
          className={cn(
            "text-label text-foreground group-data-[kind=data]/node:text-muted-foreground group-data-[state=not-reached]/node:text-muted-foreground",
            // Links come from the wording; they stay pressable above the card's target.
            details && "[&_a]:relative [&_a]:z-10"
          )}
        >
          {children}
          {spoken && <span className="sr-only">, {spoken}</span>}
        </div>
        {status && (
          <p
            id={statusId}
            data-slot="graph-node-status"
            data-tone={status.tone}
            className={cn(
              "text-label m-0 mt-1.5 flex gap-x-1.5",
              terminal && "justify-center",
              details && "[&_a]:relative [&_a]:z-10"
            )}
          >
            {/* The dot sits on the first line when the words wrap. */}
            <span className="flex h-[1lh] shrink-0 items-center">
              <StatusDot tone={status.tone} pending={status.pending} />
            </span>
            <span className={cn("min-w-0", toneWords[status.tone])}>
              {status.words}
            </span>
          </p>
        )}
        {more}
      </article>
    </Card>
  );
};
