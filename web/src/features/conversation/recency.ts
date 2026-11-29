import { startOfLocalDay } from "../../lib/local-day";

/** A run of conversations under one date heading in the Recent list. */
export interface RecencyGroup<T> {
  label: string;
  items: T[];
}

interface Dated {
  created_at: string;
  last_message_at?: string | null;
}

const monthLabel = (date: Date, now: Date): string =>
  date.toLocaleDateString(
    undefined,
    date.getFullYear() === now.getFullYear()
      ? { month: "long" }
      : { month: "long", year: "numeric" }
  );

/**
 * Groups newest-first conversations under local calendar headings: Today,
 * Yesterday, Previous 7 days, Previous 30 days, then one heading per month,
 * with the year when it isn't the current one. Groups keep the input order.
 * A conversation with no readable time goes under Earlier, at the end.
 */
export const groupByRecency = <T extends Dated>(
  items: readonly T[],
  now: Date
): RecencyGroup<T>[] => {
  const day = (offset: number) => startOfLocalDay(now, -offset);
  const bounds: [string, number][] = [
    ["Today", day(0)],
    ["Yesterday", day(1)],
    ["Previous 7 days", day(7)],
    ["Previous 30 days", day(30)],
  ];
  const groups = new Map<string, T[]>();
  const undated: T[] = [];
  for (const item of items) {
    const time = Date.parse(item.last_message_at || item.created_at);
    if (Number.isNaN(time)) {
      undated.push(item);
      continue;
    }
    const label =
      bounds.find(([, start]) => time >= start)?.[0] ??
      monthLabel(new Date(time), now);
    const group = groups.get(label);
    if (group) {
      group.push(item);
    } else {
      groups.set(label, [item]);
    }
  }
  const result = [...groups].map(([label, groupItems]) => ({
    label,
    items: groupItems,
  }));
  return undated.length
    ? [...result, { label: "Earlier", items: undated }]
    : result;
};
