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
import { useId, useState } from "react";
import type { ReactNode } from "react";

import { Button } from "../../components/button";
import { PageHeader } from "../../components/page-header";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "../../components/popover";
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
}: {
  label: string;
  icon: ReactNode;
  onClick: () => void;
  disabled?: boolean;
}) => (
  <Button
    variant="outline"
    size="icon-touch"
    aria-label={label}
    title={label}
    disabled={disabled}
    onClick={onClick}
  >
    {icon}
  </Button>
);

/** Less frequent actions behind ⋯; each item closes the menu. */
const MoreMenu = ({
  children,
}: {
  children: (close: () => void) => ReactNode;
}) => {
  const [open, setOpen] = useState(false);
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button
          variant="outline"
          size="icon-touch"
          aria-label="More actions"
          title="More actions"
        >
          <EllipsisIcon />
        </Button>
      </PopoverTrigger>
      <PopoverContent
        align="end"
        aria-label="More actions"
        className="w-64 gap-0.5 p-1.5"
      >
        {children(() => setOpen(false))}
      </PopoverContent>
    </Popover>
  );
};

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

/** The Automatic Runs switch as a menu row; the whole row toggles it. */
const AutomaticRunsItem = ({
  enabled,
  toggling,
  onToggle,
}: {
  enabled: boolean;
  toggling: boolean;
  onToggle: (enabled: boolean) => void;
}) => {
  const id = useId();
  return (
    <div className={cn(menuItem, "text-label flex items-center gap-2")}>
      <label htmlFor={id} className="flex-1 cursor-pointer">
        Automatic Runs
      </label>
      <Switch
        id={id}
        checked={enabled}
        disabled={toggling}
        onCheckedChange={onToggle}
      />
    </div>
  );
};

/** History opens on demand; the count says how many problems it holds. */
const HistoryAction = ({
  open,
  problems,
  onToggle,
}: {
  open: boolean;
  problems: number;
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
    {problems > 0 && (
      <span
        className="bg-destructive/20 text-destructive text-caption inline-flex h-5 min-w-5 items-center justify-center rounded-full px-1.5"
        aria-label={`${problems} problem${problems === 1 ? "" : "s"}`}
      >
        {problems}
      </span>
    )}
  </Button>
);

/**
 * The page's one bar while viewing: the name and its state on the left;
 * History, Edit and the icon actions on the right, with Automatic Runs and
 * Remove behind ⋯.
 */
export const AutomationViewHeader = ({
  name,
  enabled,
  toggling,
  line,
  runStarting,
  history,
  onToggle,
  onRunNow,
  onEdit,
  onAsk,
  onRemove,
}: {
  name: string;
  /** The state shown, including one asked for that is still pending. */
  enabled: boolean;
  toggling: boolean;
  line: ActionLine | undefined;
  runStarting: boolean;
  history: { open: boolean; problems: number; onToggle: () => void };
  onToggle: (enabled: boolean) => void;
  onRunNow: () => void;
  onEdit: (() => void) | undefined;
  onAsk: (() => void) | undefined;
  onRemove: () => void;
}) => (
  <PageHeader
    title={name}
    status={
      <StatusLine line={line}>
        <span className="text-muted-foreground inline-flex items-center gap-1.5">
          <StatusDot tone={enabled ? "ok" : "neutral"} />
          {enabled ? "On · runs by itself" : "Off · runs only by hand"}
        </span>
      </StatusLine>
    }
  >
    <HistoryAction {...history} />
    {onEdit && (
      <Button variant="outline" size="touch" onClick={onEdit}>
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
        label="Ask Hearth to change"
        icon={<SparklesIcon />}
        onClick={onAsk}
      />
    )}
    <MoreMenu>
      {(close) => (
        <>
          <AutomaticRunsItem
            enabled={enabled}
            toggling={toggling}
            onToggle={onToggle}
          />
          <Button
            variant="ghost"
            className={cn(menuItem, "text-destructive hover:text-destructive")}
            onClick={() => {
              close();
              onRemove();
            }}
          >
            <Trash2Icon />
            Remove…
          </Button>
        </>
      )}
    </MoreMenu>
  </PageHeader>
);

/**
 * The same bar while the Automation is edited in place: its state turns to
 * editing, and the actions become Ask, Cancel and Save, with Save as new
 * behind ⋯. Undo, Redo and the JSON view float on the flow.
 */
export const AutomationEditHeader = ({
  name,
  unsaved,
  saving,
  invalid,
  onAsk,
  onCancel,
  onSave,
  onSaveAsNew,
}: {
  name: string;
  unsaved: boolean;
  saving: boolean;
  /** A field holds text it can't apply, or the definition has issues. */
  invalid: boolean;
  onAsk: () => void;
  onCancel: () => void;
  onSave: () => void;
  onSaveAsNew: () => void;
}) => (
  <PageHeader
    title={name}
    status={
      <span className="text-violet-text inline-flex items-center gap-1.5">
        <span
          aria-hidden="true"
          className="bg-violet size-1.5 shrink-0 rounded-full"
        />
        {unsaved ? "Editing · unsaved changes" : "Editing · no changes yet"}
      </span>
    }
  >
    <IconAction
      label="Ask Hearth to change"
      icon={<SparklesIcon />}
      disabled={saving || invalid}
      onClick={onAsk}
    />
    <Button variant="outline" size="touch" disabled={saving} onClick={onCancel}>
      <XIcon />
      Cancel
    </Button>
    <Button
      size="touch"
      disabled={saving || invalid || !unsaved}
      onClick={onSave}
    >
      {saving ? "Saving…" : "Save"}
    </Button>
    <MoreMenu>
      {(close) => (
        <Button
          variant="ghost"
          className={menuItem}
          disabled={saving || invalid}
          onClick={() => {
            close();
            onSaveAsNew();
          }}
        >
          <CopyIcon />
          Save as a new Automation
        </Button>
      )}
    </MoreMenu>
  </PageHeader>
);
