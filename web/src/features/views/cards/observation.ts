import { useEffect, useState } from "react";

const ageParts = (minutes: number) => {
  if (minutes < 60) {
    return [minutes, "minute", "m"] as const;
  }
  if (minutes < 24 * 60) {
    return [Math.floor(minutes / 60), "hour", "h"] as const;
  }
  return [Math.floor(minutes / (24 * 60)), "day", "d"] as const;
};

/** Compact ages stay on the card; full words name the same evidence in Source and accessible labels. */
export const observationAge = (
  observedAt: string,
  now: number,
  style: "short" | "long" = "short"
): string | undefined => {
  const minutes = Math.floor((now - Date.parse(observedAt)) / 60_000);
  if (!Number.isFinite(minutes)) {
    return undefined;
  }
  if (minutes < 1) {
    return "just now";
  }
  const [amount, unit, short] = ageParts(minutes);
  return style === "short"
    ? `${amount}${short} ago`
    : `${amount} ${unit}${amount === 1 ? "" : "s"} ago`;
};

/** Current time, refreshed once a minute so relative ages advance while a view stays open. */
export const useMinuteClock = (): number => {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), 60_000);
    return () => clearInterval(timer);
  }, []);
  return now;
};
