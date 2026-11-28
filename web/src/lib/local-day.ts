import { useEffect, useState } from "react";

import { untilZonedMidnight } from "./zoned-time";

/** The start of the local calendar day `offset` days from `date`, in milliseconds. */
export const startOfLocalDay = (date: Date, offset = 0): number =>
  new Date(
    date.getFullYear(),
    date.getMonth(),
    date.getDate() + offset
  ).getTime();

/**
 * The start of the local calendar day, in milliseconds. It advances at local
 * midnight and when a hidden tab becomes visible again, since a suspended tab's
 * timer may not fire on time, so date headings never keep yesterday's labels.
 */
export const useLocalDay = (): number => {
  const [day, setDay] = useState(() => startOfLocalDay(new Date()));
  useEffect(() => {
    const update = () => setDay(startOfLocalDay(new Date()));
    const next = new Date(day);
    next.setDate(next.getDate() + 1);
    const timer = setTimeout(update, next.getTime() - Date.now());
    document.addEventListener("visibilitychange", update);
    return () => {
      clearTimeout(timer);
      document.removeEventListener("visibilitychange", update);
    };
  }, [day]);
  return day;
};

/**
 * Now, refreshed at the next midnight in `zone` and when a hidden tab becomes
 * visible again, so "Today" headings follow the household's calendar.
 */
export const useZonedNow = (zone: string | undefined): number => {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const update = () => setNow(Date.now());
    const timer = setTimeout(update, untilZonedMidnight(now, zone));
    document.addEventListener("visibilitychange", update);
    return () => {
      clearTimeout(timer);
      document.removeEventListener("visibilitychange", update);
    };
  }, [now, zone]);
  return now;
};
