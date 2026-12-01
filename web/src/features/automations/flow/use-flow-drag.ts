import { useReactFlow } from "@xyflow/react";
import { useState } from "react";

import type { JsonPath } from "../../../api/automation-json";
import { movesSomewhere, moveStepTo } from "./flow-edits";
import type { FlowModel, FlowNodeData } from "./flow-model";
import { plusPoint } from "./flow-parts";
import type { FlowDrag, FlowNode } from "./flow-parts";
import type { Commit } from "./use-flow-history";
import type { Box } from "./use-flow-viewport";

/** How far from a drop zone, in flow units, the pointer may be and still drop there. */
const dropReach = 72;

/** The definition path a card edits, for Steps and checks. */
export const pathOf = (data: FlowNodeData | undefined): JsonPath | undefined =>
  data && (data.kind === "step" || data.kind === "check")
    ? data.path
    : undefined;

/**
 * Dragging a card onto a line moves its Step there. Only drops that would
 * change the plan become targets; the one nearest the pointer is active. The
 * move runs through `commit`, so an invalid result is refused.
 */
export const useFlowDrag = ({
  model,
  box,
  commit,
  onPick,
  onMoved,
}: {
  model: FlowModel;
  box: (id: string) => Box;
  commit: Commit;
  onPick: (id: string) => void;
  onMoved: (id: string) => void;
}) => {
  const flow = useReactFlow();
  const [drag, setDrag] = useState<FlowDrag | null>(null);
  const [at, setAt] = useState<{
    id: string;
    position: { x: number; y: number };
  } | null>(null);

  const nearest = (event: MouseEvent | TouchEvent, targets: FlowDrag) => {
    const point = "touches" in event ? event.touches[0] : event;
    if (!point) {
      return null;
    }
    const pointer = flow.screenToFlowPosition({
      x: point.clientX,
      y: point.clientY,
    });
    let best: { id: string; distance: number } | null = null;
    for (const edge of model.edges) {
      if (targets.targets.has(edge.id)) {
        const plus = plusPoint(edge, box);
        const distance = Math.hypot(plus.x - pointer.x, plus.y - pointer.y);
        if (distance < dropReach && (!best || distance < best.distance)) {
          best = { id: edge.id, distance };
        }
      }
    }
    return best?.id ?? null;
  };

  return {
    drag,
    draggedAt: at,
    /** Track the dragged card's position from React Flow's node changes. */
    follow: (id: string, position: { x: number; y: number }) =>
      setAt({ id, position }),
    handleDragStart: (_: unknown, node: FlowNode) => {
      const from = pathOf(node.data);
      if (!from) {
        return;
      }
      onPick(node.id);
      setDrag({
        id: node.id,
        active: null,
        targets: new Set(
          model.edges
            .filter((edge) => edge.insert && movesSomewhere(from, edge.insert))
            .map((edge) => edge.id)
        ),
      });
    },
    handleDrag: (event: MouseEvent | TouchEvent) => {
      if (!drag) {
        return;
      }
      const active = nearest(event, drag);
      if (active !== drag.active) {
        setDrag({ ...drag, active });
      }
    },
    handleDragStop: (_: unknown, node: FlowNode) => {
      const from = pathOf(node.data);
      const target = model.edges.find((edge) => edge.id === drag?.active);
      setDrag(null);
      setAt(null);
      const to = target?.insert;
      if (from && to && commit((doc) => moveStepTo(doc, from, to))) {
        onMoved(node.id);
      }
    },
  };
};
