import { NodeToolbar, useInternalNode, useViewportStore } from "@xyflow/react";
import { useCallback, useState } from "react";
import type { ReactNode } from "react";

import { Button } from "../../../components/button";
import { Card } from "../../../components/card";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from "../../../components/dialog";

const gap = 20;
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
  fixed,
  title,
  onClose,
  children,
}: {
  phone: boolean;
  docked: boolean;
  editable: boolean;
  held: boolean;
  nodeId: string;
  fixed: boolean;
  /** Names the sheet for assistive technology; the panel shows its own header. */
  title: string;
  onClose: () => void;
  children: ReactNode;
}) => {
  const height = useViewportStore((state) => state.height);
  const node = useInternalNode(nodeId);
  const [x, y, zoom] = useViewportStore((state) => state.transform);
  const [panelHeight, setPanelHeight] = useState(0);
  const measure = useCallback((element: HTMLElement | null) => {
    if (!element) {
      return;
    }
    const resize = () => setPanelHeight(element.getBoundingClientRect().height);
    resize();
    const observer = new ResizeObserver(resize);
    observer.observe(element, { box: "border-box" });
    return () => observer.disconnect();
  }, []);
  const position = node?.internals.positionAbsolute;
  const left =
    x + ((position?.x ?? 0) + (node?.measured.width ?? 0)) * zoom + gap;
  const center =
    y + ((position?.y ?? 0) + (node?.measured.height ?? 0) / 2) * zoom;
  const top = Math.max(
    topInset,
    Math.min(center - panelHeight / 2, height - bottomInset - panelHeight)
  );

  const placement = fixed
    ? { left: "auto", right: 16, top: topInset }
    : { left, top };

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
      // A transformed toolbar can create a compositor dependency cycle in
      // Chromium when a CSS-anchored picker opens inside it.
      style={
        docked
          ? { transform: "none", inset: "auto 0 0", maxWidth: "100%" }
          : { transform: "none", ...placement }
      }
      className="nowheel nodrag nopan"
    >
      <Card
        render={<section ref={measure} aria-label={title} />}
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
