export const days = ["SUN", "MON", "TUE", "WED", "THU", "FRI", "SAT"] as const;
export type Day = (typeof days)[number];

export const weekdayNames: Record<Day, string> = {
  SUN: "Sunday",
  MON: "Monday",
  TUE: "Tuesday",
  WED: "Wednesday",
  THU: "Thursday",
  FRI: "Friday",
  SAT: "Saturday",
};

export type ScheduleDraft =
  | {
      kind: "cron";
      repeat: "daily" | "weekdays" | "weekends" | "selected";
      days: Day[];
      time: string;
      inactiveExpression?: string;
    }
  | {
      kind: "cron";
      repeat: "advanced";
      expression: string;
      inactivePreset?: { days: Day[]; time: string; generated: string };
    };

const digits = /^\d+$/u;
const weekdayName = /^[a-zA-Z]{3}$/u;
const weekdayIndex = (part: string) => {
  const names: readonly string[] = days;
  return names.indexOf(part.toUpperCase());
};
const weekday = (part: string) =>
  days[digits.test(part) ? Number(part) : weekdayIndex(part)];

const cronField = (field: string, maximum: number) => {
  const number = (part: string) => {
    if (digits.test(part)) {
      return Number(part);
    }
    return maximum === 6 && weekdayName.test(part) ? weekdayIndex(part) : -1;
  };
  return field.split(",").every((component) => {
    const [range, step, ...extra] = component.split("/");
    if (
      extra.length ||
      (step !== undefined &&
        !(digits.test(step) && BigInt(step) > 0n && BigInt(step) < 2n ** 63n))
    ) {
      return false;
    }
    if (range === "*") {
      return true;
    }
    const [first, last = first, ...rest] = range.split("-");
    return (
      !rest.length &&
      number(first) >= 0 &&
      number(first) <= number(last) &&
      number(last) <= maximum
    );
  });
};

const cronParts = (text: string) =>
  text.split(/\p{White_Space}+/u).filter(Boolean);

export const exactSchedule = (text: string): boolean => {
  if (new TextEncoder().encode(text).length > 512) {
    return false;
  }
  const [minute, hour, day, month, week, ...rest] = cronParts(text);
  return Boolean(
    week &&
    !rest.length &&
    day === "*" &&
    month === "*" &&
    cronField(minute, 59) &&
    cronField(hour, 23) &&
    cronField(week, 6)
  );
};

export const scheduleTime = (expression: string) => {
  const [minute, hour] = cronParts(expression);
  if (
    !digits.test(minute) ||
    !digits.test(hour) ||
    !exactSchedule(expression)
  ) {
    return "";
  }
  return [hour, minute]
    .map((item) => String(Number(item)).padStart(2, "0"))
    .join(":");
};

export const scheduleParts = (expression: string): ScheduleDraft => {
  const advanced = { kind: "cron", repeat: "advanced", expression } as const;
  const time = scheduleTime(expression);
  const week = cronParts(expression).at(-1);
  if (!time || !week) {
    return advanced;
  }
  const base = { kind: "cron", time, days: [] as Day[] } as const;
  if (week === "*") {
    return { ...base, repeat: "daily" };
  }
  if (week.split("-").map(weekday).join("-") === "MON-FRI") {
    return { ...base, repeat: "weekdays" };
  }
  const selected = week.split(",").map(weekday);
  if (
    selected.some((day) => !day) ||
    new Set(selected).size !== selected.length
  ) {
    return advanced;
  }
  if (
    selected.length === 2 &&
    selected.includes("SUN") &&
    selected.includes("SAT")
  ) {
    return { ...base, repeat: "weekends" };
  }
  return { ...base, repeat: "selected", days: selected };
};

const weekTokens = { daily: "*", weekdays: "MON-FRI", weekends: "SAT,SUN" };
export const clock = /^(?:[01]\d|2[0-3]):[0-5]\d$/u;

// Reuse untouched fields, including leading zeros and numeric weekday spelling.
export const scheduleExpression = (
  value: ScheduleDraft,
  original?: string
): string | undefined => {
  if (value.repeat === "advanced") {
    return value.expression;
  }
  if (!clock.test(value.time)) {
    return;
  }
  const { days: selected, repeat } = value;
  if (
    repeat === "selected" &&
    (!selected.length ||
      new Set(selected).size !== selected.length ||
      !selected.every((day) => days.includes(day)))
  ) {
    return;
  }
  const [hour, minute] = value.time.split(":").map(Number);
  const week = repeat === "selected" ? selected.join(",") : weekTokens[repeat];
  const prior = original && scheduleParts(original);
  if (!prior || prior.repeat === "advanced") {
    return `${minute} ${hour} * * ${week}`;
  }
  const sameDays =
    prior.repeat === repeat &&
    (repeat !== "selected" || prior.days.join(",") === week);
  if (sameDays && value.time === prior.time) {
    return original;
  }
  const parts = cronParts(original ?? "");
  return [
    Number(parts[0]) === minute ? parts[0] : minute,
    Number(parts[1]) === hour ? parts[1] : hour,
    "*",
    "*",
    sameDays ? parts[4] : week,
  ].join(" ");
};
