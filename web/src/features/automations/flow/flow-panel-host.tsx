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
 * the plan stays in view, and as a modal bottom sheet on phones, where there
 * is no room beside it.
 */
export const FlowPanelHost = ({
  phone,
  nodeId,
  title,
  onClose,
  children,
}: {
  phone: boolean;
  nodeId: string;
  /** Names the sheet for assistive technology; the panel shows its own header. */
  title: string;
  onClose: () => void;
  children: ReactNode;
}) =>
  phone ? (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent
        placement="bottom"
        data-placement="bottom"
        aria-modal="true"
        className="max-h-[75dvh] overflow-y-auto p-0"
      >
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
        asChild
        size="compact"
        className="bg-gray-1 border-gray-4 max-h-[min(640px,70vh)] w-[380px] overflow-y-auto p-0 shadow-[0_18px_60px_#000c]"
      >
        <section aria-label={title}>{children}</section>
      </Card>
    </NodeToolbar>
  );
