import { Controls, MiniMap, Panel } from "@xyflow/react";

import { formatJsonSource } from "../../../api/automation-json";
import { Button } from "../../../components/button";
import { cn } from "../../../lib/utils";
import type { AutomationDocument } from "../document";

const floating =
  "bg-gray-1/90 border-gray-4 rounded-md border shadow-[0_8px_30px_#0008] backdrop-blur";

/** Undo, Redo and the JSON view, while editing. */
const EditBar = ({
  document,
  edits,
  canRedo,
  undo,
  redo,
  showJson,
  onToggleJson,
}: {
  document: AutomationDocument;
  edits: number;
  canRedo: boolean;
  undo: () => void;
  redo: () => void;
  showJson: boolean;
  onToggleJson: () => void;
}) => (
  <Panel position="top-left" className="m-3! grid justify-items-start gap-2">
    <div className={cn(floating, "flex items-center gap-1 p-1.5")}>
      <Button
        variant="ghost"
        onClick={undo}
        disabled={edits === 0}
        title="Undo (⌘Z)"
      >
        Undo
      </Button>
      <Button
        variant="ghost"
        onClick={redo}
        disabled={!canRedo}
        title="Redo (⇧⌘Z)"
      >
        Redo
      </Button>
      <Button variant="ghost" aria-pressed={showJson} onClick={onToggleJson}>
        JSON
      </Button>
    </div>
    {showJson && (
      <pre
        className={cn(
          floating,
          "nowheel text-caption text-gray-9 max-h-[60vh] w-[min(420px,calc(100vw-48px))] overflow-auto p-3 font-mono whitespace-pre"
        )}
      >
        {formatJsonSource(document.source)}
      </pre>
    )}
  </Panel>
);

/** Everything floating over a panel canvas: zoom, minimap, editing, refusals and Jump. */
export const FlowChrome = ({
  editable,
  phone,
  document,
  edits,
  canRedo,
  undo,
  redo,
  showJson,
  onToggleJson,
  error,
  onDismissError,
  jump,
  onJump,
}: {
  editable: boolean;
  phone: boolean;
  document: AutomationDocument;
  edits: number;
  canRedo: boolean;
  undo: () => void;
  redo: () => void;
  showJson: boolean;
  onToggleJson: () => void;
  error: string | null;
  onDismissError: () => void;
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
    {editable && (
      <EditBar
        document={document}
        edits={edits}
        canRedo={canRedo}
        undo={undo}
        redo={redo}
        showJson={showJson}
        onToggleJson={onToggleJson}
      />
    )}
    {jump && (
      <Panel position="top-left" className="m-3!">
        <Button variant="outline" className={floating} onClick={onJump}>
          {jump}
        </Button>
      </Panel>
    )}
    {error && (
      <Panel position="bottom-center" className="mb-4!">
        <div
          role="alert"
          className={cn(
            floating,
            "border-destructive/50 text-label flex max-w-[min(560px,calc(100vw-48px))] items-start gap-3 px-4 py-2.5"
          )}
        >
          <p className="text-destructive [overflow-wrap:anywhere] whitespace-pre-wrap">
            {error}
          </p>
          <Button variant="ghost" className="-my-1" onClick={onDismissError}>
            Dismiss
          </Button>
        </div>
      </Panel>
    )}
  </>
);
