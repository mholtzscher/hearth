import { useState } from "react";
import type { ComponentProps, ReactNode } from "react";

import type { JsonPath } from "../../../api/automation-json";
import { Button } from "../../../components/button";
import { Input } from "../../../components/input";
import { NativeSelect } from "../../../components/native-select";
import { Textarea } from "../../../components/textarea";
import { documentValue } from "../document";
import type { AutomationDocument } from "../document";
import { replaceAt } from "./flow-edits";
import type { Commit } from "./use-flow-history";

export const pretty = (source: string) =>
  JSON.stringify(JSON.parse(source), null, 2);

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

type LazyProps = {
  value: string;
  onCommit: (value: string) => void;
} & Omit<ComponentProps<typeof Input>, "value" | "onChange">;

const LazyDraft = ({ value, onCommit, ...props }: LazyProps) => {
  const [draft, setDraft] = useState(value);
  const done = () => draft !== value && onCommit(draft);
  return (
    <Input
      {...props}
      value={draft}
      onChange={(event) => setDraft(event.target.value)}
      onBlur={done}
      onKeyDown={(event) => {
        event.stopPropagation();
        if (event.key === "Enter") {
          done();
        }
        if (event.key === "Escape") {
          setDraft(value);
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
  onCommit: (ms: number) => void;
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
      <NativeSelect
        aria-label="Unit"
        value={unit.label}
        onChange={(event) => {
          const next = units.find((u) => u.label === event.target.value);
          if (next) {
            onCommit(Math.round((ms / unit.ms) * next.ms));
          }
        }}
      >
        {units.map((u) => (
          <option key={u.label} value={u.label}>
            {u.label}
          </option>
        ))}
      </NativeSelect>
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
  onApply: (draft: string) => void;
}) => {
  const [draft, setDraft] = useState(current);
  return (
    <details>
      <summary className="text-caption text-muted-foreground cursor-pointer py-1">
        {label}
      </summary>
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
            onClick={() => onApply(draft)}
          >
            Apply
          </Button>
          <Button
            variant="ghost"
            disabled={draft === current}
            onClick={() => setDraft(current)}
          >
            Reset
          </Button>
        </div>
      </div>
    </details>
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
  const current = pretty(documentValue(document, path));
  return (
    <SourceDraft
      key={current}
      current={current}
      label={label}
      onApply={(draft) => commit((doc) => replaceAt(doc, path, draft))}
    />
  );
};
