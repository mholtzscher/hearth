import { useId } from "react";
import type { ReactNode } from "react";

import { Card } from "../../../components/card";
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

export interface GraphNodeStatus {
  tone: GraphNodeTone;
  /** The outcome in a word or two, such as "Done" or "Failed". */
  outcome: ReactNode;
  /** When it happened, already formatted. */
  at?: string;
  /** What the evidence shows. */
  evidence?: ReactNode;
  /** An exact failure or reason code, shown secondarily. */
  code?: string;
  /** Still awaiting an outcome: the dot breathes (Pending). */
  pending?: boolean;
}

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
  /** A Run's outcome and evidence for this node, below its text. */
  status?: GraphNodeStatus;
  /** Lets a fork name its sides after this node. */
  id?: string;
  className?: string;
}

/** One box of the Automation graph: a named article, not a control. */
export const GraphNode = ({
  kind,
  label,
  children,
  nodeId,
  state = "planned",
  status,
  id,
  className,
}: GraphNodeProps) => {
  const labelId = useId();
  const textId = useId();
  const statusId = useId();
  const terminal = kind === "stop" || kind === "end";
  const quiet = state === "not-reached" || state === "upcoming";
  return (
    <Card
      asChild
      size="compact"
      className={cn(
        "group/node w-full max-w-[280px] [overflow-wrap:anywhere]",
        (kind === "data" || quiet) && "bg-transparent",
        terminal && "w-auto min-w-[120px] px-4 py-2 text-center",
        className
      )}
    >
      <article
        id={id}
        data-slot="graph-node"
        data-kind={kind}
        data-state={state}
        data-node-id={nodeId}
        aria-labelledby={[
          label ? labelId : undefined,
          textId,
          status ? statusId : undefined,
        ]
          .filter(Boolean)
          .join(" ")}
      >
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
          className="text-label text-foreground group-data-[kind=data]/node:text-muted-foreground group-data-[state=not-reached]/node:text-muted-foreground group-data-[state=upcoming]/node:text-muted-foreground"
        >
          {children}
        </div>
        {status && (
          <div
            id={statusId}
            data-slot="graph-node-status"
            data-tone={status.tone}
            className={cn(
              "text-label mt-1.5 flex flex-col gap-0.5",
              terminal && "items-center"
            )}
          >
            <p
              className={cn("m-0 flex gap-x-1.5", terminal && "justify-center")}
            >
              {/* The dot sits on the first line when the words wrap. */}
              <span className="flex h-[1lh] shrink-0 items-center">
                <StatusDot tone={status.tone} pending={status.pending} />
              </span>
              <span className="min-w-0">
                <span className={toneWords[status.tone]}>{status.outcome}</span>
                {status.at && (
                  <span className="text-muted-foreground"> · {status.at}</span>
                )}
              </span>
            </p>
            {status.evidence && (
              <p data-slot="graph-node-evidence" className="text-gray-9 m-0">
                {status.evidence}
              </p>
            )}
            {status.code && (
              <p
                data-slot="graph-node-code"
                className="text-muted-foreground m-0 font-mono"
              >
                {status.code}
              </p>
            )}
          </div>
        )}
      </article>
    </Card>
  );
};
