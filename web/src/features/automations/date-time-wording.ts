import type {
  AutomationDateTimeCondition,
  AutomationDateTimeEvidence,
} from "../../api/types";

const monthNames = [
  "Jan",
  "Feb",
  "Mar",
  "Apr",
  "May",
  "Jun",
  "Jul",
  "Aug",
  "Sep",
  "Oct",
  "Nov",
  "Dec",
];

const monthDay = (value: string) =>
  `${monthNames[Number(value.slice(0, 2)) - 1]} ${Number(value.slice(3))}`;

const through = (start: string, end: string) =>
  start === end ? start : `${start} through ${end}`;

export const dateTimeSummary = ({
  time,
  date,
  annual,
  weekdays,
  months,
}: AutomationDateTimeCondition): string => {
  const parts: string[] = [];
  if (time) {
    const overnight = time.end < time.start ? " (overnight)" : "";
    parts.push(
      `from ${time.start} up to but excluding ${time.end}${overnight}`
    );
  }
  if (date) {
    parts.push(through(date.start, date.end));
  }
  if (annual) {
    const crossing = annual.end < annual.start ? " (across New Year)" : "";
    const range = through(monthDay(annual.start), monthDay(annual.end));
    parts.push(`${range} every year${crossing}`);
  }
  if (weekdays) {
    const days = weekdays.map(
      (day) => day.charAt(0).toUpperCase() + day.slice(1)
    );
    parts.push(days.join(", "));
  }
  if (months) {
    parts.push(months.map((month) => monthNames[month - 1]).join(", "));
  }
  return `Household time: ${parts.join("; ")}`;
};

const digits = (value: number) => String(value).padStart(2, "0");

const utcOffset = (seconds: number) => {
  const absolute = Math.abs(seconds);
  const hours = digits(Math.floor(absolute / 3600));
  const minutes = digits(Math.floor(absolute / 60) % 60);
  const remainder = absolute % 60;
  const suffix = remainder === 0 ? "" : `:${digits(remainder)}`;
  const sign = seconds < 0 ? "-" : "+";
  return `UTC${sign}${hours}:${minutes}${suffix}, ${sign}${absolute} s`;
};

export const dateTimeReading = (node: AutomationDateTimeEvidence) =>
  `${node.local_time.replace("T", " ")} ${node.timezone} (${utcOffset(node.offset_seconds)})`;
