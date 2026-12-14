import { Controls, MiniMap, Panel } from "@xyflow/react";
import { BracesIcon, PlusIcon, Redo2Icon, Undo2Icon } from "lucide-react";
import { useState } from "react";

import { formatJsonSource } from "../../../api/automation-json";
import { Button } from "../../../components/button";
import { Textarea } from "../../../components/textarea";
import { cn } from "../../../lib/utils";
import type { FlowHistory } from "./use-flow-history";

const floating =
  "bg-gray-1/90 border-gray-4 rounded-md border shadow-[0_8px_30px_#0008] backdrop-blur";

const EditBar = ({
  compact,
  onAddTrigger,
  history,
}: {
  compact: boolean;
  onAddTrigger: (opener: HTMLElement) => void;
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
        className={cn(
          floating,
          "flex max-w-full flex-wrap items-center",
          !compact && "gap-1 p-1"
        )}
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
        <Button
          variant="ghost"
          size="touch"
          aria-label="Add Trigger"
          onClick={(event) => onAddTrigger(event.currentTarget)}
        >
          <PlusIcon aria-hidden />
          Add Trigger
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

/** Everything floating over a panel canvas: zoom, minimap, editing, refusals and Jump. */
export const FlowChrome = ({
  docked,
  compact,
  onAddTrigger,
  editable,
  phone,
  history,
  jump,
  onJump,
}: {
  compact: boolean;
  onAddTrigger: (opener: HTMLElement) => void;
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
    {editable && (
      <EditBar
        compact={compact}
        history={history}
        onAddTrigger={onAddTrigger}
      />
    )}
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
