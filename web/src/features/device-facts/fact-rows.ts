import type { DeviceFact } from "../../api/device-facts.ts";

export interface FactRow {
  fact: DeviceFact;
  fromSnapshot: boolean;
  fromLive: boolean;
}

export interface EntityEnrichment {
  name: string;
  type: string;
  deviceId: string;
  deviceName: string;
  unit?: string;
}

/** Merge snapshot ∪ live, keyed by stable fct_ id, newest stream sequence first.
    Origins indicate which current buffers contain the fact. The delivery
    with the highest stream sequence wins across both buffers, so a
    fact tailed live and then republished past the duplicate window (arriving in
    a refreshed snapshot) keeps the republish's metadata, not the older one. */
export const mergeFactRows = (
  snapshotFacts: DeviceFact[],
  liveFacts: DeviceFact[]
): FactRow[] => {
  const byId = new Map<string, FactRow>();
  const merge = (
    fact: DeviceFact,
    fromSnapshot: boolean,
    fromLive: boolean
  ) => {
    const existing = byId.get(fact.id);
    if (!existing) {
      byId.set(fact.id, { fact, fromSnapshot, fromLive });
      return;
    }
    byId.set(fact.id, {
      fact:
        fact.streamSequence > existing.fact.streamSequence
          ? fact
          : existing.fact,
      fromSnapshot: existing.fromSnapshot || fromSnapshot,
      fromLive: existing.fromLive || fromLive,
    });
  };
  for (const fact of snapshotFacts) {
    merge(fact, true, false);
  }
  for (const fact of liveFacts) {
    merge(fact, false, true);
  }
  return [...byId.values()].toSorted(
    (a, b) => b.fact.streamSequence - a.fact.streamSequence
  );
};
