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
import type { SelectOption } from "../../../components/select";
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
  <label className="text-label grid min-w-0 grid-cols-1 gap-1.5">
    <span className="font-medium">{label}</span>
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

export const useHeldBack = (prefix = "") => {
  const report = useContext(HeldBack);
  const key = prefix + useId();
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
  multiline?: boolean;
  onCommit: (value: string) => Committed;
} & Omit<ComponentProps<typeof Input>, "value" | "onChange">;

const LazyDraft = ({ value, onCommit, multiline, ...props }: LazyProps) => {
  const [draft, setDraft] = useState(value);
  const [refused, setRefused] = useState(false);
  const held = useHeldBack();
  const settle = (next: boolean) => {
    setRefused(next);
    held.hold(next);
  };
  const done = () => {
    // A retried edit must still respect other fields’ holds, but not its own.
    if (refused) {
      held.hold(false);
    }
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
  if (multiline) {
    return (
      <Textarea
        aria-label={props["aria-label"]}
        aria-invalid={refused}
        className={
          typeof props.className === "string" ? props.className : "min-h-24"
        }
        value={draft}
        onChange={(event) => setDraft(event.target.value)}
        onBlur={done}
        onKeyDown={(event) => {
          event.stopPropagation();
          if (event.key === "Escape") {
            setDraft(value);
            settle(false);
          }
        }}
      />
    );
  }
  return (
    <Input
      size="auto"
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

export const StepSelect = ({
  label,
  value,
  fallback = value,
  labeled = true,
  options,
  onChange,
}: {
  label: string;
  value: string;
  fallback?: string;
  labeled?: boolean;
  options: SelectOption[];
  onChange: (value: string) => void;
}) => {
  const id = useId();
  const selector = (
    <Select
      id={id}
      size="auto"
      aria-label={labeled ? undefined : label}
      value={value}
      options={
        options.some((option) => option.value === value)
          ? options
          : [{ value, label: fallback }, ...options]
      }
      onValueChange={(next) => {
        if (next !== null) {
          onChange(next);
        }
      }}
    />
  );
  if (!labeled) {
    return selector;
  }
  // The SDK listbox stays in the DOM beside its trigger. Wrapping both in
  // a label forwards option clicks to the trigger and reopens the list.
  return (
    <div className="text-label grid min-w-0 grid-cols-1 gap-1.5">
      <label htmlFor={id} className="font-medium">
        {label}
      </label>
      {selector}
    </div>
  );
};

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
  labeled = false,
}: {
  ms: number;
  onCommit: (ms: number) => Committed;
  className?: string;
  labeled?: boolean;
}) => {
  const unit =
    units.toReversed().find((candidate) => ms % candidate.ms === 0) ?? units[0];
  const duration = (
    <LazyInput
      aria-label="Duration"
      type="number"
      min={0.001}
      step="any"
      value={String(ms / unit.ms)}
      onCommit={(value) => onCommit(Math.round(Number(value) * unit.ms))}
    />
  );
  const selector = (
    <StepSelect
      labeled={labeled}
      label="Unit"
      value={unit.label}
      options={units.map(({ label }) => ({ value: label, label }))}
      onChange={(value) => {
        const next = units.find((u) => u.label === value);
        if (next) {
          onCommit(Math.round((ms / unit.ms) * next.ms));
        }
      }}
    />
  );
  if (labeled) {
    return (
      <div className="grid grid-cols-2 gap-3">
        <Field label="Duration">{duration}</Field>
        {selector}
      </div>
    );
  }
  return (
    <div
      className={`grid grid-cols-[minmax(0,1fr)_auto] gap-2 ${className ?? ""}`}
    >
      {duration}
      {selector}
    </div>
  );
};

export const Disclosure = ({
  label,
  children,
}: {
  label: string;
  children: ReactNode;
}) => (
  <Collapsible>
    <CollapsibleTrigger className="text-label flex min-h-11 w-full cursor-pointer items-center gap-2 text-left font-medium">
      {label}
    </CollapsibleTrigger>
    <CollapsiblePanel hiddenUntilFound keepMounted>
      <div className="grid min-w-0 grid-cols-1 gap-3 pt-1">{children}</div>
    </CollapsiblePanel>
  </Collapsible>
);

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
  const held = useHeldBack("source:");
  return (
    <Disclosure label={label}>
      <Textarea
        aria-label={label}
        value={draft}
        spellCheck={false}
        onChange={(event) => {
          const next = event.target.value;
          setDraft(next);
          held.hold(next !== current);
        }}
        className="text-label min-h-40 min-w-0 font-mono"
      />
      <div className="flex gap-2">
        <Button
          size="touch"
          variant="outline"
          disabled={draft === current}
          onClick={() => {
            // Its own earlier refusal must not block this attempt.
            held.hold(false);
            if (onApply(draft)) {
              setDraft(current);
            } else {
              held.hold(true);
            }
          }}
        >
          Apply
        </Button>
        <Button
          size="touch"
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
    </Disclosure>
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
