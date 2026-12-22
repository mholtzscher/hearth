import { useId } from "react";

import { dateTimeConditionSchema } from "../../api/automation-date-time";
import type { JsonPath } from "../../api/automation-json";
import type {
  AutomationDateTimeCondition,
  AutomationDateTimeRange,
} from "../../api/types";
import { Button } from "../../components/button";
import { Checkbox } from "../../components/checkbox";
import { Input } from "../../components/input";
import type { Context } from "./condition-editor";
import { defaultTime } from "./date-time-editor-defaults";
import { editAutomationDocument } from "./document";
import { hint } from "./reading-fields";

const filters = [
  ["time", "Time"],
  ["date", "Date range"],
  ["annual", "Annual range"],
  ["weekdays", "Weekdays"],
  ["months", "Months"],
] as const;

type Filter = (typeof filters)[number][0];

const initial = {
  time: defaultTime,
  date: { start: "", end: "" },
  annual: { start: "01-01", end: "12-31" },
  weekdays: ["mon", "tue", "wed", "thu", "fri"],
  months: [1],
};

const ranges = {
  time: {
    type: "time",
    label: "time",
    help: "Includes the start minute and stops before the end minute. An earlier end runs overnight.",
    error: "Enter two different times.",
  },
  date: {
    type: "date",
    label: "date",
    help: "Both dates count, including the end date.",
    error: "Enter valid dates with the end on or after the start.",
  },
  annual: {
    type: "text",
    label: "month and day",
    help: "Use MM-DD. Both days count each year. An earlier end crosses New Year’s Day.",
    error: "Enter a real month and day in MM-DD format, such as 02-29.",
  },
};

interface EditorProps {
  ctx: Context;
  path: JsonPath;
  value: AutomationDateTimeCondition;
}

const days = ["mon", "tue", "wed", "thu", "fri", "sat", "sun"];
const months = "Jan Feb Mar Apr May Jun Jul Aug Sep Oct Nov Dec".split(" ");

const Bounds = ({
  ctx,
  path,
  filter,
  range,
}: Omit<EditorProps, "value"> & {
  filter: keyof typeof ranges;
  range: AutomationDateTimeRange;
}) => {
  const id = useId();
  const spec = ranges[filter];
  const key = JSON.stringify(path);
  const draft = ctx.invalid[key];
  const shown: AutomationDateTimeRange = draft ? JSON.parse(draft) : range;
  const change = (next: AutomationDateTimeRange) => {
    // Hold the pair together so either end can resolve a range error.
    ctx.commit((current) => {
      const raw = JSON.stringify(next);
      if (!dateTimeConditionSchema.shape[filter].safeParse(next).success) {
        ctx.setInvalid(key, raw);
        return;
      }
      const updated = editAutomationDocument(current, path, raw);
      ctx.setInvalid(key, null);
      return updated;
    });
  };
  return (
    <>
      <p className={hint} id={id}>
        {spec.help}
      </p>
      {(["start", "end"] as const).map((bound) => (
        <label className="grid min-w-0 gap-1" key={bound}>
          {bound === "start" ? "Start" : "End"} {spec.label}
          <Input
            aria-describedby={draft ? `${id} ${id}-error` : id}
            aria-invalid={Boolean(draft)}
            className="w-full min-w-0"
            size="auto"
            type={spec.type}
            value={shown[bound]}
            onChange={(event) =>
              change({ ...shown, [bound]: event.target.value })
            }
          />
        </label>
      ))}
      {draft && (
        <div className="text-destructive" id={`${id}-error`} role="alert">
          {spec.error}
          <Button
            size="touch"
            variant="ghost"
            onClick={() => ctx.setInvalid(key, null)}
          >
            Reset
          </Button>
        </div>
      )}
    </>
  );
};
const FilterFields = ({
  ctx,
  path,
  filter,
  value,
}: EditorProps & { filter: Filter }) => {
  if (filter === "weekdays" || filter === "months") {
    const selected: (string | number)[] = value[filter] ?? [];
    return (
      <div className="flex flex-wrap gap-x-3">
        {(filter === "months" ? months : days).map((label, index) => {
          const item = filter === "months" ? index + 1 : label;
          const checked = selected.includes(item);
          return (
            <label
              className="flex min-h-9 items-center gap-2 capitalize"
              key={label}
            >
              <Checkbox
                checked={checked}
                disabled={checked && selected.length === 1}
                size="auto"
                onCheckedChange={(next) =>
                  ctx.apply(
                    path,
                    JSON.stringify(
                      next
                        ? [...selected, item]
                        : selected.filter((entry) => entry !== item)
                    )
                  )
                }
              />
              {label}
            </label>
          );
        })}
      </div>
    );
  }
  return (
    <Bounds
      ctx={ctx}
      path={path}
      filter={filter}
      range={value[filter] ?? initial[filter]}
    />
  );
};

export const DateTimeEditor = ({ ctx, path, value }: EditorProps) => {
  const active = filters.filter(([key]) => value[key] !== undefined);
  return (
    <div className="text-label grid min-w-0 gap-3">
      <p className={hint}>
        All selected filters must match household time. At midnight, even during
        an overnight range, the new day’s date, weekday and month apply.
      </p>
      {filters.map(([filter, label]) => {
        const target = [...path, filter];
        const key = JSON.stringify(target);
        const saved = value[filter] !== undefined;
        const enabled = saved || ctx.invalid[key] !== undefined;
        const toggle = (next: boolean) => {
          if (filter === "date" && !saved) {
            ctx.commit((current) => {
              ctx.setInvalid(key, next ? JSON.stringify(initial.date) : null);
              return current;
            });
            return;
          }
          ctx.apply(target, next ? JSON.stringify(initial[filter]) : undefined);
        };
        return (
          <fieldset className="grid min-w-0 gap-2" key={filter}>
            <legend>
              <label className="flex min-h-9 items-center gap-2 font-medium">
                <Checkbox
                  size="auto"
                  checked={enabled}
                  disabled={saved && active.length === 1}
                  onCheckedChange={toggle}
                />
                {label}
              </label>
            </legend>
            {enabled && (
              <FilterFields
                ctx={ctx}
                filter={filter}
                path={target}
                value={value}
              />
            )}
          </fieldset>
        );
      })}
    </div>
  );
};
