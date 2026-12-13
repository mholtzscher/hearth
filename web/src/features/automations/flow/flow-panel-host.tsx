import { NodeToolbar, Position } from "@xyflow/react";
import type { ReactNode } from "react";

import { Card } from "../../../components/card";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from "../../../components/dialog";

/**
 * Where the selected card's panel opens: beside the card on wider screens, so
 * the plan stays in view, and as a modal sheet on phones and narrow canvases.
 */
export const FlowPanelHost = ({
  phone,
  editable,
  nodeId,
  title,
  onClose,
  children,
}: {
  phone: boolean;
  editable: boolean;
  nodeId: string;
  /** Names the sheet for assistive technology; the panel shows its own header. */
  title: string;
  onClose: () => void;
  children: ReactNode;
}) =>
  phone ? (
    <Dialog
      open
      presentation="sheet"
      onOpenChange={(open, details) => {
        // A swipe could discard unfinished text held only in the editor.
        if (editable && details.reason === "swipe") {
          details.cancel();
        } else if (!open) {
          onClose();
        }
      }}
    >
      <DialogContent className="max-h-[75dvh]">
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
      align="start"
      offset={20}
      className="nowheel nodrag nopan"
    >
      <Card
        render={<section aria-label={title} />}
        size="compact"
        className="bg-gray-1 border-gray-4 max-h-[min(640px,70vh)] w-[380px] overflow-y-auto p-0 shadow-[0_18px_60px_#000c]"
      >
        {children}
      </Card>
    </NodeToolbar>
  );
