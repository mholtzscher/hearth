import { useId } from "react";
import type { ReactNode } from "react";

import { Card } from "../../../components/card";
import { cn } from "../../../lib/utils";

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

/** The plan draws every node as planned; a run view adds the states a Run records. */
export type GraphNodeState = "planned";

interface GraphNodeProps {
  kind: GraphNodeKind;
  /** The kind label above the text, such as "Command" or "When". */
  label?: ReactNode;
  /** What the node does, in the read view's wording. Long text wraps. */
  children: ReactNode;
  /** The definition id this node stands for: a Step id, or a `#` id for start, stop and end. */
  nodeId?: string;
  /** Recorded as `data-state` for state styling. */
  state?: GraphNodeState;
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
  id,
  className,
}: GraphNodeProps) => {
  const labelId = useId();
  const textId = useId();
  const terminal = kind === "stop" || kind === "end";
  return (
    <Card
      asChild
      size="compact"
      className={cn(
        "group/node w-full max-w-[280px] [overflow-wrap:anywhere]",
        kind === "data" && "bg-transparent",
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
        aria-labelledby={label ? `${labelId} ${textId}` : textId}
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
          className="text-label text-foreground group-data-[kind=data]/node:text-muted-foreground"
        >
          {children}
        </div>
      </article>
    </Card>
  );
};
