import { useEffect, useState } from "react";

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
