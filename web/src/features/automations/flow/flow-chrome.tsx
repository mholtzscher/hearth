import { Controls, MiniMap, Panel } from "@xyflow/react";
import { BracesIcon, Redo2Icon, Undo2Icon } from "lucide-react";
import { useState } from "react";

import { formatJsonSource } from "../../../api/automation-json";
import { Button } from "../../../components/button";
import { cn } from "../../../lib/utils";
import type { FlowHistory } from "./use-flow-history";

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
      className="m-3! grid max-w-[calc(100%-24px)] grid-cols-[minmax(0,1fr)] justify-items-start gap-2"
    >
      <div className={cn(floating, "flex items-center gap-1 p-1.5")}>
        <Button
          variant="ghost"
          onClick={() => history.undo()}
          disabled={history.edits === 0}
          title="Undo (⌘Z)"
          aria-label="Undo"
          size={compact ? "icon" : "default"}
        >
          {compact ? <Undo2Icon aria-hidden /> : "Undo"}
        </Button>
        <Button
          variant="ghost"
          onClick={() => history.redo()}
          disabled={!history.canRedo}
          title="Redo (⇧⌘Z)"
          aria-label="Redo"
          size={compact ? "icon" : "default"}
        >
          {compact ? <Redo2Icon aria-hidden /> : "Redo"}
        </Button>
        <Button
          variant="ghost"
          aria-pressed={showJson}
          aria-label="JSON"
          title="JSON"
          size={compact ? "icon" : "default"}
          onClick={() => setShowJson((shown) => !shown)}
        >
          {compact ? <BracesIcon aria-hidden /> : "JSON"}
        </Button>
      </div>
      {showJson && (
        <pre
          data-slot="flow-json"
          className={cn(
            floating,
            "nowheel text-caption text-gray-9 max-h-[60vh] w-[420px] max-w-full overflow-auto p-3 font-mono whitespace-pre"
          )}
        >
          {formatJsonSource(history.document.source)}
        </pre>
      )}
    </Panel>
  );
};

/** Everything floating over a panel canvas: zoom, minimap, editing, refusals and Jump. */
export const FlowChrome = ({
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
  history: FlowHistory;
  /** What Jump says, when a drawn Run stopped or is somewhere. */
  jump?: string;
  onJump: () => void;
}) => (
  <>
    <Controls
      showInteractive={false}
      position="bottom-left"
      className="border-gray-4 overflow-hidden rounded-md border"
    />
    {!phone && (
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
        <Button variant="outline" className={floating} onClick={onJump}>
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
