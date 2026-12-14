import { useId } from "react";

import { Checkbox } from "../../components/checkbox";
import {
  Collapsible,
  CollapsiblePanel,
  CollapsibleTrigger,
} from "../../components/collapsible";
import { Input } from "../../components/input";
import { useHouseholdTime } from "../household/household-settings";
import { Pick, hint } from "./reading-fields";
import {
  days,
  exactSchedule,
  scheduleExpression,
  scheduleParts,
  scheduleTime,
} from "./trigger-draft";
import type { Day, ScheduleDraft } from "./trigger-draft";
import { weekdayNames } from "./trigger-schedule-values";

const repeats = [
  { value: "daily", label: "Every day" },
  { value: "weekdays", label: "Weekdays" },
  { value: "weekends", label: "Weekends" },
  { value: "selected", label: "Selected days" },
  { value: "advanced", label: "Advanced" },
] satisfies { value: ScheduleDraft["repeat"]; label: string }[];

const field = "text-label grid min-w-0 grid-cols-1 gap-1.5 font-medium";
const error = "text-label text-destructive";

const DayPicker = ({
  selected,
  change,
}: {
  selected: Day[];
  change: (next: Day[]) => void;
}) => {
  const message = useId();
  return (
    <fieldset
      className="text-label min-w-0"
      aria-describedby={selected.length ? undefined : message}
    >
      <legend className="font-medium">Days of the week</legend>
      <div className="grid grid-cols-2 gap-x-2">
        {days.map((day) => (
          <label
            className="flex min-h-9 items-center gap-2 pointer-coarse:min-h-11"
            key={day}
          >
            <Checkbox
              size="auto"
              checked={selected.includes(day)}
              onCheckedChange={(checked) =>
                change(
                  checked
                    ? [...selected, day]
                    : selected.filter((item) => item !== day)
                )
              }
            />
            {weekdayNames[day]}
          </label>
        ))}
      </div>
      {!selected.length && (
        <p className={hint} id={message}>
          Choose at least one day.
        </p>
      )}
    </fieldset>
  );
};

export const Schedule = ({
  value,
  onChange,
}: {
  value: ScheduleDraft;
  onChange: (next: ScheduleDraft) => void;
}) => {
  const { status, zone } = useHouseholdTime();
  const missingZone =
    status === "loading"
      ? "Loading household time zone…"
      : "Household time zone unavailable.";
  const zoneId = useId();
  const help = useId();
  const changeRepeat = (choice: string) => {
    const repeat = repeats.find((item) => item.value === choice)?.value;
    if (!repeat) {
      return;
    }
    if (repeat === "advanced") {
      if (value.repeat === "advanced") {
        return;
      }
      const generated = scheduleExpression(value) ?? "";
      onChange({
        kind: "cron",
        repeat,
        expression: value.inactiveExpression ?? generated,
        inactivePreset: { days: value.days, time: value.time, generated },
      });
      return;
    }
    if (value.repeat !== "advanced") {
      onChange({ ...value, repeat });
      return;
    }
    const parsed = scheduleParts(value.expression);
    const previous = value.inactivePreset;
    onChange({
      kind: "cron",
      repeat,
      inactiveExpression:
        value.expression === previous?.generated ? undefined : value.expression,
      days: parsed.repeat === "selected" ? parsed.days : (previous?.days ?? []),
      time: value.expression
        ? scheduleTime(value.expression)
        : (previous?.time ?? ""),
    });
  };

  const advanced = value.repeat === "advanced";
  const invalid =
    advanced &&
    value.expression.trim() !== "" &&
    !exactSchedule(value.expression);
  const original = advanced ? "" : (value.inactiveExpression ?? "");

  return (
    <div className="grid min-w-0 grid-cols-1 gap-3">
      <div
        className={advanced ? "grid min-w-0 gap-3" : "grid grid-cols-2 gap-3"}
      >
        <Pick
          label="Schedule"
          value={value.repeat}
          options={repeats}
          change={changeRepeat}
        />
        {advanced ? (
          <label className={field}>
            Exact cron
            <Input
              className="w-full min-w-0"
              size="auto"
              value={value.expression}
              required
              aria-invalid={invalid}
              aria-describedby={`${zoneId} ${help}`}
              onChange={(event) =>
                onChange({ ...value, expression: event.currentTarget.value })
              }
            />
          </label>
        ) : (
          <label className={field}>
            Time
            <Input
              className="w-full min-w-0"
              type="time"
              size="auto"
              value={value.time}
              required
              aria-describedby={zoneId}
              onChange={(event) =>
                onChange({ ...value, time: event.currentTarget.value })
              }
            />
          </label>
        )}
      </div>
      <p className={hint} id={zoneId} aria-live="polite">
        {zone ? `Household time (${zone})` : missingZone}
      </p>
      {advanced ? (
        <p className={invalid ? error : hint} id={help}>
          Use minute, hour, * * and days of the week, for example{" "}
          <code>15 7 * * MON,THU</code>. Use a positive number after /, such as{" "}
          <code>*/15</code>. Limit: 512 bytes.
        </p>
      ) : (
        <>
          {exactSchedule(original) && !scheduleTime(original) && (
            <p className={hint}>
              Switching to this schedule replaces the times in{" "}
              <code className="wrap-anywhere">{original}</code> with one time.
            </p>
          )}
          {value.repeat === "selected" && (
            <DayPicker
              selected={value.days}
              change={(next) => onChange({ ...value, days: next })}
            />
          )}
        </>
      )}
      <Collapsible>
        <CollapsibleTrigger>Clock changes and missed times</CollapsibleTrigger>
        <CollapsiblePanel>
          <p className={hint}>
            Hearth skips times that don’t exist when clocks move forward in
            spring. When clocks move back in autumn, both occurrences of a
            repeated minute can start the Automation. Hearth never replays
            missed times.
          </p>
        </CollapsiblePanel>
      </Collapsible>
    </div>
  );
};
