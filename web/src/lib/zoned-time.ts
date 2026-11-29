/**
 * Instants as wall-clock words in one IANA time zone. `zone` undefined means
 * the runtime's own zone, used only when the household's is unknown.
 */

const formatters = new Map<string, Intl.DateTimeFormat>();
const formatter = (
  zone: string | undefined,
  options: Intl.DateTimeFormatOptions
) => {
  const key = `${zone ?? ""}|${JSON.stringify(options)}`;
  let found = formatters.get(key);
  if (!found) {
    found = new Intl.DateTimeFormat(undefined, { ...options, timeZone: zone });
    formatters.set(key, found);
  }
  return found;
};

const at = (instant: string | number | Date) =>
  instant instanceof Date ? instant : new Date(instant);

/** "5:30 PM" */
export const zonedClock = (
  instant: string | number | Date,
  zone: string | undefined
): string =>
  formatter(zone, { hour: "numeric", minute: "2-digit" }).format(at(instant));

/** "Nov 6, 5:30 PM" */
export const zonedDateTime = (
  instant: string | number | Date,
  zone: string | undefined
): string =>
  formatter(zone, {
    month: "short",
    day: "numeric",
    hour: "numeric",
    minute: "2-digit",
  }).format(at(instant));

/** "Nov 6, 2026, 5:30:01 PM EST": an exact instant with seconds and the zone. */
export const zonedExact = (
  instant: string | number | Date,
  zone: string | undefined
): string =>
  formatter(zone, {
    year: "numeric",
    month: "short",
    day: "numeric",
    hour: "numeric",
    minute: "2-digit",
    second: "2-digit",
    timeZoneName: "short",
  }).format(at(instant));

/** "Sat, Nov 7", with the year when `withYear`. */
export const zonedDayName = (
  instant: string | number | Date,
  zone: string | undefined,
  withYear = false
): string =>
  formatter(zone, {
    weekday: "short",
    month: "short",
    day: "numeric",
    ...(withYear ? { year: "numeric" } : {}),
  }).format(at(instant));

interface ZonedParts {
  year: number;
  month: number;
  day: number;
  hour: number;
  minute: number;
  second: number;
}

const zonedParts = (
  instant: string | number | Date,
  zone: string | undefined
): ZonedParts => {
  const parts = formatter(zone, {
    year: "numeric",
    month: "numeric",
    day: "numeric",
    hour: "numeric",
    minute: "numeric",
    second: "numeric",
    hourCycle: "h23",
  }).formatToParts(at(instant));
  const value = (type: Intl.DateTimeFormatPartTypes) =>
    Number(parts.find((part) => part.type === type)?.value ?? 0);
  return {
    year: value("year"),
    month: value("month"),
    day: value("day"),
    hour: value("hour") % 24,
    minute: value("minute"),
    second: value("second"),
  };
};

/** The calendar day an instant falls on in the zone, as "2026-11-07". */
export const zonedDay = (
  instant: string | number | Date,
  zone: string | undefined
): string => {
  const { year, month, day } = zonedParts(instant, zone);
  return `${String(year).padStart(4, "0")}-${String(month).padStart(2, "0")}-${String(day).padStart(2, "0")}`;
};

/** The calendar day `offset` days from `day` ("2026-11-07"), across months and years. */
export const shiftDay = (day: string, offset: number): string => {
  const [year, month, date] = day.split("-").map(Number);
  return new Date(Date.UTC(year, month - 1, date + offset))
    .toISOString()
    .slice(0, 10);
};

/** Whether two instants fall on the same calendar day in the zone. */
export const sameZonedDay = (
  a: string | number | Date,
  b: string | number | Date,
  zone: string | undefined
): boolean => zonedDay(a, zone) === zonedDay(b, zone);

/** How far the zone's wall clock is ahead of UTC at an instant, in ms. */
const zoneOffset = (instant: number, zone: string | undefined): number => {
  const { year, month, day, hour, minute, second } = zonedParts(instant, zone);
  return (
    Date.UTC(year, month - 1, day, hour, minute, second) -
    Math.floor(instant / 1000) * 1000
  );
};

/**
 * Milliseconds from `now` until the zone's next calendar midnight, across a
 * daylight-saving change's 23- or 25-hour day. At least a second.
 */
export const untilZonedMidnight = (
  now: number,
  zone: string | undefined
): number => {
  const { year, month, day } = zonedParts(now, zone);
  const midnight = Date.UTC(year, month - 1, day + 1);
  // Midnight's offset can differ from now's; a second pass settles on it.
  const guess = midnight - zoneOffset(midnight, zone);
  const next = midnight - zoneOffset(guess, zone);
  return Math.max(1000, next - now);
};
