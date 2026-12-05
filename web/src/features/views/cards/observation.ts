import { useEffect, useState } from "react";

/** How long the afterglow dot stays lit; matches --animate-arrival in index.css. */
export const ARRIVAL_DOT_MS = 2400;
/** A displayed change is news only after its reading held still this long (longer than the 60s chart refresh). */
export const ARRIVAL_QUIET_MS = 120_000;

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

/** Displayed content and its evidence time, including ineligible readings so recovery cannot replay them. */
export interface Arrival {
  updatedAt: string;
  shown: string;
  eligible?: boolean;
}

interface SeenReading {
  at: number;
  shown: string;
  /** Observation time of the last newer change to what the card shows. */
  changedAt: number;
}

const firstSeen = (item: Arrival): SeenReading => {
  const at = Date.parse(item.updatedAt);
  return { at, shown: item.shown, changedAt: at };
};

/** Records newer evidence for one reading and says whether it is news. */
const advance = (
  previous: SeenReading | undefined,
  item: Arrival
): { next: SeenReading; news: boolean } => {
  if (!previous) {
    return { next: firstSeen(item), news: false };
  }
  const at = Date.parse(item.updatedAt);
  if (at < previous.at) {
    return { next: previous, news: false };
  }
  // Newer data that changes the display; a unit switch at the same time is not a change.
  const changed = at > previous.at && item.shown !== previous.shown;
  return {
    next: {
      at,
      shown: item.shown,
      changedAt: changed ? at : previous.changedAt,
    },
    news:
      changed &&
      item.eligible !== false &&
      at - previous.changedAt >= ARRIVAL_QUIET_MS,
  };
};

interface ArrivalTrack {
  identity: string;
  seen: Map<string, SeenReading>;
}

/** Compare each Entity independently: an older row can change while a newer row stays still. */
export const useArrivals = (
  arrivals: (Arrival & { key: string })[]
): boolean => {
  const [lit, setLit] = useState(false);
  const observed = arrivals.filter((item) =>
    Number.isFinite(Date.parse(item.updatedAt))
  );
  const eligible = observed.filter((item) => item.eligible !== false);
  const identity = JSON.stringify(observed);
  const [tracked, setTracked] = useState<ArrivalTrack>(() => ({
    identity,
    seen: new Map(observed.map((item) => [item.key, firstSeen(item)])),
  }));
  // Record each Entity's evidence while rendering the reading that carries it.
  // A change after a quiet spell is news and lights the dot unless it is already
  // lit. Ineligible readings still advance the record, so recovery cannot replay
  // a change and the quiet window restarts from it.
  if (tracked.identity !== identity) {
    const seen = new Map(tracked.seen);
    let news = false;
    for (const item of observed) {
      const result = advance(seen.get(item.key), item);
      if (result.news) {
        news = true;
      }
      seen.set(item.key, result.next);
    }
    setTracked({ identity, seen });
    // A lit dot is never restarted: lighting it again changes nothing.
    if (eligible.length === 0) {
      setLit(false);
    } else if (news) {
      setLit(true);
    }
  }
  useEffect(() => {
    if (!lit) {
      return;
    }
    const timer = setTimeout(() => setLit(false), ARRIVAL_DOT_MS);
    return () => clearTimeout(timer);
  }, [lit]);
  return eligible.length > 0 && lit;
};

/**
 * Returns true while the afterglow dot is lit.
 * A change is news when newer data changes what the card shows after the
 * reading held still for ARRIVAL_QUIET_MS of observation time, so same-value
 * re-reports and chatty sensors stay dark. A lit dot is not restarted. The
 * first reading a card shows is never news: opening a view lights nothing.
 */
export const useArrival = (arrival: Arrival | undefined): boolean =>
  useArrivals(arrival ? [{ ...arrival, key: "reading" }] : []);
