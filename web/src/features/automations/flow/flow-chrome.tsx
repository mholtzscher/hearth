import {
  Controls,
  MiniMap,
  Panel,
  useViewportStore,
  ViewportPortal,
} from "@xyflow/react";
import { BracesIcon, PlusIcon, Redo2Icon, Undo2Icon } from "lucide-react";
import { useState } from "react";

import { formatJsonSource } from "../../../api/automation-json";
import { Button } from "../../../components/button";
import { Textarea } from "../../../components/textarea";
import { cn } from "../../../lib/utils";
import type { FlowHistory } from "./use-flow-history";
import { panelRoom, triggerRoom } from "./use-flow-viewport";
import type { Box } from "./use-flow-viewport";

const floating =
  "bg-gray-1/90 border-gray-4 rounded-md border shadow-[0_8px_30px_#0008] backdrop-blur";

/** Undo, Redo and the JSON view, while editing. */
const EditBar = ({
  compact,
  history,
}: {
  compact: boolean;
  history: FlowHistory;
}) => {
  const [showJson, setShowJson] = useState(false);
  return (
    <Panel
      position="top-left"
      className={cn(
        "grid max-h-[calc(100%-24px)] grid-cols-[minmax(0,1fr)] grid-rows-[auto_minmax(0,1fr)] justify-items-start gap-2",
        compact ? "m-1! max-w-[calc(100%-8px)]" : "m-3! max-w-[calc(100%-24px)]"
      )}
    >
      <div
        className={cn(floating, "flex items-center", !compact && "gap-1 p-1")}
      >
        <Button
          variant="ghost"
          onClick={() => history.undo()}
          disabled={history.edits === 0}
          title="Undo (⌘Z)"
          aria-label="Undo"
          size={compact ? "icon-touch" : "touch"}
        >
          {compact ? <Undo2Icon aria-hidden /> : "Undo"}
        </Button>
        <Button
          variant="ghost"
          onClick={() => history.redo()}
          disabled={!history.canRedo}
          title="Redo (⇧⌘Z)"
          aria-label="Redo"
          size={compact ? "icon-touch" : "touch"}
        >
          {compact ? <Redo2Icon aria-hidden /> : "Redo"}
        </Button>
        <Button
          variant="ghost"
          aria-pressed={showJson}
          aria-label="JSON"
          title="JSON"
          size={compact ? "icon-touch" : "touch"}
          onClick={() => setShowJson((shown) => !shown)}
        >
          {compact ? <BracesIcon aria-hidden /> : "JSON"}
        </Button>
      </div>
      {showJson && (
        <div
          data-slot="flow-json"
          className="h-[60vh] max-h-full w-[420px] max-w-full"
        >
          <Textarea
            aria-label="Automation JSON"
            readOnly
            value={formatJsonSource(history.document.source)}
            className={cn(
              floating,
              "nowheel text-caption text-gray-9 h-full min-h-0 w-full resize-none overflow-auto p-3 font-mono whitespace-pre"
            )}
          />
        </div>
      )}
    </Panel>
  );
};

/** A full-size target beside the last When, wrapping above the row if needed. */
export const AddTriggerButton = ({
  start,
  inspector,
  onOpen,
}: {
  start: Box;
  inspector: { anchorRight: number; fixed: boolean } | undefined;
  onOpen: (target: HTMLElement) => void;
}) => {
  const [x, , zoom] = useViewportStore((state) => state.transform);
  const width = useViewportStore((state) => state.width);
  const right = x + (start.x + start.width) * zoom;
  // The inspector opens just beyond its card. Even a different card's
  // inspector can cover the last When, so wrap over the visible row.
  const limit = inspector?.fixed ? width - panelRoom : width;
  const available =
    inspector && !inspector.fixed
      ? Math.min(width, x + inspector.anchorRight * zoom)
      : limit;
  const wraps = right + triggerRoom > available;
  if (!start.width) {
    return null;
  }
  return (
    <ViewportPortal>
      <div
        className="nodrag nopan pointer-events-auto absolute origin-top-left"
        style={{
          left: wraps
            ? (Math.min(right, available - 8) - x) / zoom
            : start.x + start.width,
          top: wraps ? start.y : start.y + start.height / 2,
          transform: `scale(${1 / zoom}) ${wraps ? "translate(-100%, -52px)" : "translate(16px, -50%)"}`,
        }}
      >
        <Button
          size="touch"
          variant="outline"
          data-flow-trigger=""
          className="bg-background border-dashed"
          onClick={(event) => onOpen(event.currentTarget)}
        >
          <PlusIcon aria-hidden />
          Add Trigger
        </Button>
      </div>
    </ViewportPortal>
  );
};

/** Everything floating over a panel canvas: zoom, minimap, editing, refusals and Jump. */
export const FlowChrome = ({
  docked,
  compact,
  editable,
  phone,
  history,
  jump,
  onJump,
}: {
  compact: boolean;
  editable: boolean;
  phone: boolean;
  docked: boolean;
  history: FlowHistory;
  /** What Jump says, when a drawn Run stopped or is somewhere. */
  jump?: string;
  onJump: () => void;
}) => (
  <>
    {!docked && (
      <Controls
        showInteractive={false}
        position="bottom-left"
        className="border-gray-4 overflow-hidden rounded-md border [&>button]:size-11!"
      />
    )}
    {!phone && !docked && (
      <MiniMap
        pannable
        zoomable
        position="bottom-right"
        ariaLabel="Overview"
        className="border-gray-4 overflow-hidden rounded-md border"
        style={{ width: 120, height: 90 }}
      />
    )}
    {editable && <EditBar compact={compact} history={history} />}
    {jump && (
      <Panel position="top-left" className="m-3!">
        <Button
          size="touch"
          variant="outline"
          className={floating}
          onClick={onJump}
        >
          {jump}
        </Button>
      </Panel>
    )}
    {history.error && (
      <Panel position="bottom-center" className="mb-4!">
        <div
          role="alert"
          className={cn(
            floating,
            "border-destructive/50 text-label flex max-w-[min(560px,calc(100vw-48px))] items-start gap-3 px-4 py-2.5"
          )}
        >
          <p className="text-destructive [overflow-wrap:anywhere] whitespace-pre-wrap">
            {history.error}
          </p>
          <Button
            variant="ghost"
            size="touch"
            className="-my-1"
            onClick={history.handleDismissError}
          >
            Dismiss
          </Button>
        </div>
      </Panel>
    )}
  </>
);
