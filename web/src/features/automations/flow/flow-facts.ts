import { useEffect, useState } from "react";

import { useBaseUrlVersion } from "../../../api/client";
import type { NotificationDestination } from "../../../api/notifications";
import type { Automation, Entity } from "../../../api/types";
import { collection } from "../resources";
import type { FlowFacts } from "./flow-words";

const noFacts: FlowFacts = { entities: [], destinations: [], automations: [] };

/**
 * Names for the canvas from Core: every Entity, destination and Automation.
 * Each read is best effort; until it arrives, references show their IDs.
 */
export const useFlowFacts = (): FlowFacts => {
  const backend = useBaseUrlVersion();
  const [loaded, setLoaded] = useState<{
    backend: number;
    facts: FlowFacts;
  } | null>(null);
  useEffect(() => {
    let active = true;
    const load = async () => {
      const [entities, destinations, automations] = await Promise.allSettled([
        collection<Entity>("/v1/entities"),
        collection<NotificationDestination>("/v1/notification-destinations"),
        collection<Automation>("/v1/automations"),
      ]);
      if (!active) {
        return;
      }
      setLoaded({
        backend,
        facts: {
          entities: entities.status === "fulfilled" ? entities.value : [],
          destinations:
            destinations.status === "fulfilled" ? destinations.value : [],
          automations:
            automations.status === "fulfilled"
              ? automations.value.map((automation) => ({
                  id: automation.id,
                  name: automation.definition.name,
                }))
              : [],
        },
      });
    };
    void load();
    return () => {
      active = false;
    };
  }, [backend]);
  return loaded?.backend === backend ? loaded.facts : noFacts;
};
