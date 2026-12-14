import {
  NodeToolbar,
  Position,
  useInternalNode,
  useViewportStore,
} from "@xyflow/react";
import type { ReactNode } from "react";

import { Button } from "../../../components/button";
import { Card } from "../../../components/card";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from "../../../components/dialog";

const topInset = 16;
// Clear the 90px overview, its bottom margin and the gap above it.
const bottomInset = 120;

/**
 * Where the selected card's panel opens: beside the card on wider screens, so
 * the plan stays in view, and as a modal sheet on phones and narrow canvases.
 */
export const FlowPanelHost = ({
  phone,
  docked,
  editable,
  held,
  nodeId,
  title,
  onClose,
  children,
}: {
  phone: boolean;
  docked: boolean;
  editable: boolean;
  held: boolean;
  nodeId: string;
  /** Names the sheet for assistive technology; the panel shows its own header. */
  title: string;
  onClose: () => void;
  children: ReactNode;
}) => {
  const height = useViewportStore((state) => state.height);
  const node = useInternalNode(nodeId);
  const center = useViewportStore(({ transform }) => {
    if (!node) {
      return 0;
    }
    const y =
      node.internals.positionAbsolute.y + (node.measured.height ?? 0) / 2;
    return y * transform[2] + transform[1];
  });

  return phone ? (
    <Dialog
      open
      presentation="sheet"
      onOpenChange={(open, details) => {
        if (!open && held) {
          details.cancel();
          onClose();
        } else if (editable && details.reason === "swipe") {
          details.cancel();
        } else if (!open) {
          onClose();
        }
      }}
    >
      <DialogContent className="max-h-[min(75dvh,var(--available-height,75dvh))] overscroll-contain">
        <DialogTitle className="sr-only">{title}</DialogTitle>
        <DialogDescription className="sr-only">
          Edit or inspect this part of the Automation
        </DialogDescription>
        {children}
      </DialogContent>
    </Dialog>
  ) : (
    <NodeToolbar
      nodeId={nodeId}
      isVisible
      position={Position.Right}
      align="center"
      // Translate independently of React Flow's transform. Percentages use
      // the live toolbar height, including any newly opened disclosures.
      style={
        docked
          ? { transform: "none", inset: "auto 0 0", maxWidth: "100%" }
          : {
              translate: `0 clamp(calc(${topInset - center}px + 50%), 0px, calc(${height - bottomInset - center}px - 50%))`,
            }
      }
      offset={20}
      className="nowheel nodrag nopan"
    >
      <Card
        render={<section aria-label={title} />}
        size="compact"
        style={{
          maxHeight: Math.min(
            640,
            docked ? height - 80 : height - topInset - bottomInset
          ),
        }}
        className="bg-gray-1 border-gray-4 mx-auto flex w-[380px] max-w-full flex-col overflow-y-auto overscroll-contain p-0 shadow-lg"
      >
        {children}
      </Card>
    </NodeToolbar>
  );
};

export const DraftRecovery = ({
  blocked,
  undo,
  hasEdits,
}: {
  blocked: boolean;
  undo: () => void;
  hasEdits: boolean;
}) =>
  blocked ? (
    <div
      role="alert"
      className="bg-gray-2 sticky bottom-0 z-10 flex shrink-0 flex-wrap items-center gap-2 border-t px-4 py-2"
    >
      <p className="text-label min-w-[min(100%,9rem)] flex-1">
        Correct, apply or reset the unfinished edit before leaving.
      </p>
      <Button size="touch" variant="outline" onClick={undo}>
        {hasEdits ? "Undo last edit" : "Reset draft"}
      </Button>
    </div>
  ) : null;
