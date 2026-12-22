import { z } from "zod";

import type {
  AutomationDateTimeCondition,
  AutomationDateTimeEvidence,
  AutomationDateTimeRange,
} from "./types.ts";

const weekdays = ["sun", "mon", "tue", "wed", "thu", "fri", "sat"] as const;
const minute = z.iso.time({ precision: -1 });
const calendarDate = z.iso.date().refine((date) => !date.startsWith("0000-"));
const monthDay = z
  .string()
  .refine((day) => z.iso.date().safeParse(`2000-${day}`).success);
const range = (bound: z.ZodType<string>) =>
  z.strictObject({ start: bound, end: bound });
const unique = (values: unknown[]) => new Set(values).size === values.length;

export const dateTimeConditionSchema = z
  .strictObject({
    id: z.string().min(1),
    kind: z.literal("date_time"),
    time: range(minute)
      .refine(({ start, end }) => start !== end)
      .optional(),
    date: range(calendarDate)
      .refine(({ start, end }) => start <= end)
      .optional(),
    annual: range(monthDay).optional(),
    weekdays: z.array(z.enum(weekdays)).min(1).refine(unique).optional(),
    months: z.array(z.int().min(1).max(12)).min(1).refine(unique).optional(),
  })
  .refine(({ time, date, annual, weekdays: days, months }) =>
    Boolean(time || date || annual || days || months)
  );

export const dateTimeEvidenceSchema = z.strictObject({
  id: z.string().min(1),
  kind: z.literal("date_time"),
  local_time: z
    .string()
    .refine(
      (reading) =>
        reading[10] === "T" &&
        calendarDate.safeParse(reading.slice(0, 10)).success &&
        minute.safeParse(reading.slice(11)).success
    ),
  timezone: z.string().min(1).regex(/^\S+$/u),
  offset_seconds: z.int().gt(-86_400).lt(86_400),
  result: z.enum(["true", "false"]),
});

const inRange = (
  value: string,
  { start, end }: AutomationDateTimeRange,
  inclusive: boolean
) => {
  const beforeEnd = inclusive ? value <= end : value < end;
  return start <= end
    ? value >= start && beforeEnd
    : value >= start || beforeEnd;
};

const matches = (
  { time, date, annual, weekdays: days, months }: AutomationDateTimeCondition,
  local: Date,
  reading: string
) =>
  (!time || inRange(reading.slice(11), time, false)) &&
  (!date || inRange(reading.slice(0, 10), date, true)) &&
  (!annual || inRange(reading.slice(5, 10), annual, true)) &&
  (!days || days.includes(weekdays[local.getUTCDay()])) &&
  (!months || months.includes(local.getUTCMonth() + 1));

const instant = z.iso.datetime({ offset: true });

export const checkDateTimeEvidence = (
  evaluatedAt: unknown,
  node: AutomationDateTimeEvidence,
  condition?: AutomationDateTimeCondition,
  first?: AutomationDateTimeEvidence
) => {
  // Apply the recorded offset even if the browser's timezone rules have changed.
  const local = new Date(
    Date.parse(instant.parse(evaluatedAt)) + node.offset_seconds * 1000
  );
  if (
    (first &&
      (first.timezone !== node.timezone ||
        first.offset_seconds !== node.offset_seconds ||
        first.local_time !== node.local_time)) ||
    local.toISOString().slice(0, 16) !== node.local_time ||
    (condition &&
      matches(condition, local, node.local_time) !== (node.result === "true"))
  ) {
    throw new Error("Inconsistent Automation date and time evidence.");
  }
};
