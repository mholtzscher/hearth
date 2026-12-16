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
import { useId } from "react";
import type { ReactNode } from "react";

import { Button } from "../../components/button";
import {
  Menu,
  MenuContent,
  MenuItem,
  MenuTrigger,
} from "../../components/menu";
import { PageHeader } from "../../components/page-header";
import {
  Popover,
  PopoverClose,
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
  chatOpen,
  onRemove,
}: {
  name: string;
  /** The state shown, including one asked for that is still pending. */
  enabled: boolean;
  toggling: boolean;
  line: ActionLine | undefined;
  runStarting: boolean;
  history: { open: boolean; onToggle: () => void };
  onToggle: (enabled: boolean) => void;
  onRunNow: () => void;
  onEdit: (() => void) | undefined;
  chatOpen: boolean;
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
        expanded={chatOpen}
        label={chatOpen ? "Close Hearth" : "Ask Hearth"}
        icon={<SparklesIcon />}
        onClick={onAsk}
      />
    )}
    <Popover>
      <PopoverTrigger render={moreButton} />
      <PopoverContent
        align="end"
        aria-label="More actions"
        className="w-64 gap-0.5 p-1.5"
      >
        <AutomaticRunsItem
          enabled={enabled}
          toggling={toggling}
          onToggle={onToggle}
        />
        <PopoverClose
          render={
            <Button
              variant="ghost"
              className={cn(
                menuItem,
                "text-destructive hover:text-destructive"
              )}
            />
          }
          onClick={onRemove}
        >
          <Trash2Icon />
          Remove…
        </PopoverClose>
      </PopoverContent>
    </Popover>
  </PageHeader>
);

export const AutomationEditHeader = ({
  settings,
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
  onSaveAsNew?: () => Promise<boolean>;
}) => (
  <PageHeader
    title={name}
    status={
      <span className="text-violet-text inline-flex items-center gap-1.5">
        <span
          aria-hidden="true"
          className="bg-violet size-1.5 shrink-0 rounded-full"
        />
        Editing · {unsaved ? "unsaved changes" : "no changes yet"}
      </span>
    }
  >
    <IconAction
      expanded={chatOpen}
      label={chatOpen ? "Close Hearth" : "Ask Hearth"}
      icon={<SparklesIcon />}
      onClick={onAsk}
    />
    {settings}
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
    {onSaveAsNew && (
      <Menu>
        <MenuTrigger render={moreButton} />
        <MenuContent align="end" aria-label="More actions" className="w-64">
          <MenuItem
            className={cn(
              menuItem,
              "text-muted-foreground data-highlighted:text-foreground gap-2"
            )}
            disabled={saving || invalid}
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
