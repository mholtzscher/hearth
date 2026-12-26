import { useEffect, useReducer } from "react";

import { openDeviceFacts } from "../../api/device-facts.ts";
import type { DeviceFactEvent } from "../../api/device-facts.ts";
import type { FactRow } from "./fact-rows.ts";

export const BUFFER_LIMIT = 250;
interface Feed {
  rows: FactRow[];
  delivered: number;
  malformed: number;
  segment: number;
  overflows: number;
  state: "connecting" | "live" | "off" | "reconnecting" | "closed";
}
type Action = DeviceFactEvent | { type: "clear" | "enable" | "disable" };
const update = (feed: Feed, event: Action): Feed => {
  switch (event.type) {
    case "fact": {
      // Local arrival IDs survive process sequence reuse and buffer clears.
      const delivered = feed.delivered + 1;
      const row = {
        fact: event.fact,
        id: String(delivered),
        segment: feed.segment,
      };
      return {
        ...feed,
        delivered,
        rows: [row, ...feed.rows.slice(0, BUFFER_LIMIT - 1)],
      };
    }
    case "gap": {
      return {
        ...feed,
        segment: feed.segment + 1,
        overflows: feed.overflows + Number(event.reason === "overflow"),
      };
    }
    case "invalid": {
      return { ...feed, malformed: feed.malformed + 1 };
    }
    case "clear": {
      return { ...feed, rows: [] };
    }
    case "open": {
      return { ...feed, state: "live" };
    }
    case "enable": {
      return { ...feed, state: "connecting" };
    }
    case "disable": {
      return { ...feed, state: "off" };
    }
    default: {
      return { ...feed, state: event.type };
    }
  }
};
export const useLiveFacts = () => {
  const [feed, dispatch] = useReducer(update, {
    rows: [],
    delivered: 0,
    malformed: 0,
    segment: 0,
    overflows: 0,
    state: "connecting",
  });
  const enabled = feed.state !== "off" && feed.state !== "closed";
  useEffect(() => {
    if (!enabled) {
      return;
    }
    try {
      return openDeviceFacts(dispatch);
    } catch {
      dispatch({ type: "closed" });
    }
  }, [enabled]);
  return {
    ...feed,
    enabled,
    onClear: () => dispatch({ type: "clear" }),
    onEnabledChange: (next: boolean) =>
      dispatch({ type: next ? "enable" : "disable" }),
  };
};
