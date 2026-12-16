import {
  CopyIcon,
  EllipsisIcon,
  HistoryIcon,
  PencilIcon,
  PlayIcon,
  SparklesIcon,
  Trash2Icon,
  XIcon,
} from "lucide-react";
import type { ReactNode } from "react";

import { Button } from "../../components/button";
import {
  Menu,
  MenuContent,
  MenuItem,
  MenuTrigger,
} from "../../components/menu";
import { PageHeader } from "../../components/page-header";
import { Switch } from "../../components/switch";
import { cn } from "../../lib/utils";
import { StatusDot } from "../views/controls/status-dot";
import type { RunTone } from "./plain-run-wording";

/** One reserved line of feedback for the header's actions. */
export interface ActionLine {
  tone: RunTone;
  words: string;
  pending?: boolean;
}

const lineWords: Record<RunTone, string> = {
  ok: "text-muted-foreground",
  info: "text-muted-foreground",
  neutral: "text-muted-foreground",
  warn: "text-warning",
  error: "text-destructive",
};

/** An icon-only action: its name is its accessible name and its tooltip. */
const IconAction = ({
  label,
  icon,
  onClick,
  disabled,
  expanded,
}: {
  label: string;
  icon: ReactNode;
  onClick: () => void;
  disabled?: boolean;
  expanded?: boolean;
}) => (
  <Button
    variant="outline"
    size="icon-touch"
    aria-label={label}
    aria-expanded={expanded}
    title={label}
    disabled={disabled}
    onClick={onClick}
  >
    {icon}
  </Button>
);

const moreButton = (
  <Button
    variant="outline"
    size="icon-touch"
    aria-label="More actions"
    title="More actions"
  >
    <EllipsisIcon />
  </Button>
);

const menuItem = "max-tablet:h-11 h-10 w-full justify-start px-2.5";

/** The state beside the name, and the line every action speaks on. */
const StatusLine = ({
  children,
  line,
}: {
  children: ReactNode;
  line: ActionLine | undefined;
}) => (
  <p className="m-0 flex flex-wrap items-center gap-x-2 gap-y-0.5">
    {children}
    <span
      data-slot="automation-action-line"
      className="inline-flex items-center gap-1.5"
      aria-live="polite"
    >
      {line && (
        <>
          <span aria-hidden="true" className="text-muted-foreground">
            ·
          </span>
          <StatusDot tone={line.tone} pending={line.pending} />
          <span className={lineWords[line.tone]}>{line.words}</span>
        </>
      )}
    </span>
  </p>
);

export interface AutomaticRuns {
  afterSave?: boolean;
  enabled: boolean;
  toggling: boolean;
  onToggle: (enabled: boolean) => void;
  line: ActionLine | undefined;
}

const AutomaticRunsSwitch = ({
  runs,
  blocked = false,
}: {
  runs: AutomaticRuns;
  blocked?: boolean;
}) => (
  <span
    className="text-muted-foreground inline-flex items-center gap-2"
    title={blocked ? "Save or cancel your changes first" : undefined}
  >
    <Switch
      aria-label={runs.afterSave ? "Turn on after saving" : "Automatic Runs"}
      checked={runs.enabled}
      disabled={runs.toggling || blocked}
      onCheckedChange={(enabled) => runs.onToggle(enabled)}
    />
    {runs.afterSave ? (
      <span>Turn on after saving</span>
    ) : (
      <span>
        {runs.enabled ? "Runs automatically" : "Paused · Run now still works"}
      </span>
    )}
  </span>
);

/** History opens on demand, beside the flow or as a sheet on phones. */
const HistoryAction = ({
  open,
  onToggle,
}: {
  open: boolean;
  onToggle: () => void;
}) => (
  <Button
    variant="outline"
    size="touch"
    aria-expanded={open}
    onClick={onToggle}
  >
    <HistoryIcon />
    {/* On a phone the icon and count carry it, so the row fits. */}
    <span className="max-tablet:sr-only">History</span>
  </Button>
);

export const AutomationViewHeader = ({
  name,
  runs,
  onDuplicate,
  runStarting,
  history,
  onRunNow,
  onEdit,
  onAsk,
  chatOpen,
  onRemove,
}: {
  name: string;
  runs: AutomaticRuns;
  onDuplicate?: () => void;
  runStarting: boolean;
  history: { open: boolean; onToggle: () => void };
  onRunNow: () => void;
  onEdit: (() => void) | undefined;
  chatOpen: boolean;
  onAsk: (() => void) | undefined;
  onRemove: () => void;
}) => (
  <PageHeader
    title={name}
    status={
      <StatusLine line={runs.line}>
        <AutomaticRunsSwitch runs={runs} />
      </StatusLine>
    }
  >
    <HistoryAction {...history} />
    {onEdit && (
      <Button
        variant="outline"
        size="touch"
        disabled={runs.toggling}
        onClick={onEdit}
      >
        <PencilIcon />
        Edit
      </Button>
    )}
    <IconAction
      label="Run now"
      icon={<PlayIcon />}
      disabled={runStarting}
      onClick={onRunNow}
    />
    {onAsk && (
      <IconAction
        expanded={chatOpen}
        label={chatOpen ? "Close Hearth" : "Ask Hearth"}
        icon={<SparklesIcon />}
        onClick={onAsk}
      />
    )}
    <Menu
      onAction={(value) => (value === "remove" ? onRemove() : onDuplicate?.())}
    >
      <MenuTrigger render={moreButton} />
      <MenuContent align="end" aria-label="More actions" className="w-52">
        {onDuplicate && (
          <MenuItem value="duplicate" disabled={runs.toggling}>
            <CopyIcon aria-hidden className="size-4" /> Duplicate
          </MenuItem>
        )}
        <MenuItem
          className="text-destructive"
          value="remove"
          disabled={runs.toggling}
        >
          <Trash2Icon aria-hidden className="size-4" /> Remove…
        </MenuItem>
      </MenuContent>
    </Menu>
  </PageHeader>
);

export const AutomationEditHeader = ({
  settings,
  runs,
  name,
  unsaved,
  saving,
  invalid,
  onAsk,
  chatOpen,
  onCancel,
  onSave,
  onSaveAsNew,
}: {
  name: string;
  unsaved: boolean;
  saving: boolean;
  /** A field holds text it can't apply, or the definition has issues. */
  invalid: boolean;
  chatOpen: boolean;
  onAsk: () => void;
  onCancel: () => void;
  onSave: () => void;
  settings: ReactNode;
  runs?: AutomaticRuns;
  onSaveAsNew?: () => Promise<boolean>;
}) => (
  <PageHeader
    title={name}
    status={
      <StatusLine line={runs?.line}>
        {runs && (
          <AutomaticRunsSwitch
            runs={runs}
            blocked={
              (!runs.afterSave && unsaved) || invalid || saving
            }
          />
        )}
        <span className="text-violet-text inline-flex items-center gap-1.5">
          <span
            aria-hidden="true"
            className="bg-violet size-1.5 shrink-0 rounded-full"
          />
          Editing · {unsaved ? "unsaved changes" : "no changes yet"}
        </span>
      </StatusLine>
    }
  >
    <IconAction
      expanded={chatOpen}
      label={chatOpen ? "Close Hearth" : "Ask Hearth"}
      icon={<SparklesIcon />}
      onClick={onAsk}
    />
    {settings}
    <Button
      variant="outline"
      size="touch"
      disabled={saving || runs?.toggling}
      onClick={onCancel}
    >
      <XIcon />
      Cancel
    </Button>
    <Button
      size="touch"
      disabled={saving || runs?.toggling || invalid || !unsaved}
      onClick={onSave}
    >
      {saving ? "Saving…" : "Save"}
    </Button>
    {onSaveAsNew && (
      <Menu>
        <MenuTrigger render={moreButton} />
        <MenuContent align="end" aria-label="More actions" className="w-64">
          <MenuItem
            className={cn(
              menuItem,
              "text-muted-foreground data-highlighted:text-foreground gap-2"
            )}
            disabled={saving || runs?.toggling || invalid}
            onSelect={() => onSaveAsNew()}
          >
            <CopyIcon aria-hidden className="size-4 shrink-0" />
            Save as a new Automation
          </MenuItem>
        </MenuContent>
      </Menu>
    )}
  </PageHeader>
);
