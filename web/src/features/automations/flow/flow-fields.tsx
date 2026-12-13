import { createContext, useContext, useEffect, useId, useState } from "react";
import type { ComponentProps, ReactNode } from "react";

import { formatJsonSource } from "../../../api/automation-json";
import type { JsonPath } from "../../../api/automation-json";
import { Button } from "../../../components/button";
import {
  Collapsible,
  CollapsiblePanel,
  CollapsibleTrigger,
} from "../../../components/collapsible";
import { Input } from "../../../components/input";
import { Select } from "../../../components/select";
import { Textarea } from "../../../components/textarea";
import { documentValue } from "../document";
import type { AutomationDocument } from "../document";
import { replaceAt } from "./flow-edits";
import type { Commit } from "./use-flow-history";

export const Field = ({
  label,
  children,
}: {
  label: string;
  children: ReactNode;
}) => (
  // oxlint-disable-next-line jsx-a11y/label-has-associated-control -- children are the control
  <label className="text-label grid gap-1">
    <span className="text-caption text-muted-foreground">{label}</span>
    {children}
  </label>
);

/**
 * Where a field reports text the definition refused, so the host holds Save
 * back while the form shows something other than what would be saved. The
 * edit panel provides it; without it a refused field goes back to its value.
 */
export const HeldBack = createContext<
  ((key: string, held: boolean) => void) | null
>(null);

const useHeldBack = () => {
  const report = useContext(HeldBack);
  const key = useId();
  useEffect(() => () => report?.(key, false), [report, key]);
  return {
    available: report !== null,
    hold: (held: boolean) => report?.(key, held),
  };
};

/** False when the definition refused the edit; true or nothing when it took. */
type Committed = boolean | undefined;

type LazyProps = {
  value: string;
  onCommit: (value: string) => Committed;
} & Omit<ComponentProps<typeof Input>, "value" | "onChange">;

const LazyDraft = ({ value, onCommit, ...props }: LazyProps) => {
  const [draft, setDraft] = useState(value);
  const [refused, setRefused] = useState(false);
  const held = useHeldBack();
  const settle = (next: boolean) => {
    setRefused(next);
    held.hold(next);
  };
  const done = () => {
    if (draft === value) {
      settle(false);
    } else if (onCommit(draft) === false) {
      if (held.available) {
        settle(true);
      } else {
        setDraft(value);
      }
    } else {
      // Accepted; a value equal to the saved one ("1.0" for 1) keeps this mounted.
      settle(false);
    }
  };
  return (
    <Input
      {...props}
      value={draft}
      aria-invalid={refused || props["aria-invalid"]}
      onChange={(event) => setDraft(event.target.value)}
      onBlur={done}
      onKeyDown={(event) => {
        event.stopPropagation();
        if (event.key === "Enter") {
          done();
        }
        if (event.key === "Escape") {
          setDraft(value);
          settle(false);
        }
      }}
    />
  );
};

/** Commit a text field on blur or Enter rather than per keystroke. */
export const LazyInput = (props: LazyProps) => (
  <LazyDraft key={props.value} {...props} />
);

const units = [
  { label: "seconds", ms: 1000 },
  { label: "minutes", ms: 60_000 },
  { label: "hours", ms: 3_600_000 },
] as const;

/** A duration as a number and the largest whole unit it divides into. */
export const DurationInput = ({
  ms,
  onCommit,
  className,
}: {
  ms: number;
  onCommit: (ms: number) => Committed;
  className?: string;
}) => {
  const unit =
    units.toReversed().find((candidate) => ms % candidate.ms === 0) ?? units[0];
  return (
    <div
      className={`grid grid-cols-[minmax(0,1fr)_auto] gap-2 ${className ?? ""}`}
    >
      <LazyInput
        aria-label="Duration"
        type="number"
        min={1}
        value={String(ms / unit.ms)}
        onCommit={(value) => onCommit(Math.round(Number(value) * unit.ms))}
      />
      <Select
        aria-label="Unit"
        value={unit.label}
        options={units.map(({ label }) => ({ value: label, label }))}
        onValueChange={(value) => {
          const next = units.find((u) => u.label === value);
          if (next) {
            onCommit(Math.round((ms / unit.ms) * next.ms));
          }
        }}
      />
    </div>
  );
};

const SourceDraft = ({
  current,
  label,
  onApply,
}: {
  current: string;
  label: string;
  onApply: (draft: string) => boolean;
}) => {
  const [draft, setDraft] = useState(current);
  const held = useHeldBack();
  return (
    <Collapsible>
      <CollapsibleTrigger className="text-caption text-muted-foreground cursor-pointer py-1">
        {label}
      </CollapsibleTrigger>
      <CollapsiblePanel hiddenUntilFound keepMounted>
        <div className="mt-1 grid gap-2">
          <Textarea
            aria-label={label}
            value={draft}
            spellCheck={false}
            onChange={(event) => setDraft(event.target.value)}
            className="text-caption min-h-40 font-mono"
          />
          <div className="flex gap-2">
            <Button
              variant="outline"
              disabled={draft === current}
              onClick={() => {
                // Its own earlier refusal must not block this attempt.
                held.hold(false);
                held.hold(!onApply(draft));
              }}
            >
              Apply
            </Button>
            <Button
              variant="ghost"
              disabled={draft === current}
              onClick={() => {
                setDraft(current);
                held.hold(false);
              }}
            >
              Reset
            </Button>
          </div>
        </div>
      </CollapsiblePanel>
    </Collapsible>
  );
};

/** Edit any part of the definition as JSON: the escape hatch under every form. */
export const SourceEditor = ({
  document,
  path,
  commit,
  label = "JSON",
}: {
  document: AutomationDocument;
  path: JsonPath;
  commit: Commit;
  label?: string;
}) => {
  const current = formatJsonSource(documentValue(document, path));
  return (
    <SourceDraft
      key={current}
      current={current}
      label={label}
      onApply={(draft) => commit((doc) => replaceAt(doc, path, draft))}
    />
  );
};
