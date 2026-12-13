import { createContext, useContext } from "react";

import type { Device, Entity } from "../../../api/types";
import { flowSummaries } from "./flow-summaries";

export type { FlowSummary } from "./flow-summaries";

/** What the canvas knows beyond the definition: names for ids. */
export interface FlowFacts {
  entities: readonly Entity[];
  devices: readonly Device[];
  destinations: readonly { id: string; name: string }[];
  automations: readonly { id: string; name: string }[];
  /** Whether the Automations list arrived, so an absent child is missing. */
  automationsLoaded: boolean;
}

export interface FlowWords extends ReturnType<typeof flowSummaries> {
  facts: FlowFacts;
}

/** Plain household wording from the read view, with a terse exact fallback. */
export const flowWords = (facts: FlowFacts): FlowWords => ({
  facts,
  ...flowSummaries(facts),
});

export const FlowWordsContext = createContext<FlowWords | null>(null);

export const useFlowWords = () => {
  const words = useContext(FlowWordsContext);
  if (!words) {
    throw new Error("FlowWordsContext is missing");
  }
  return words;
};
