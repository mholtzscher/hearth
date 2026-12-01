import { useEffect, useState } from "react";

import { useBaseUrlVersion } from "../../../api/client";
import type { NotificationDestination } from "../../../api/notifications";
import type { Automation, Device, Entity } from "../../../api/types";
import { entityLabelText } from "../automation-read";
import type { AutomationReferences } from "../automation-references";
import type { AutomationDocument } from "../document";
import { collection } from "../resources";
import type { FlowFacts } from "./flow-words";

const noFacts: FlowFacts = {
  entities: [],
  devices: [],
  destinations: [],
  automations: [],
  automationsLoaded: false,
};

const settled = <T>(result: PromiseSettledResult<T[]>): T[] =>
  result.status === "fulfilled" ? result.value : [];

/** The Operations an Entity's catalog support allows; none for a sensor. */
export const operationsOf = (support: Record<string, unknown> | undefined) => {
  const operations = support?.operations;
  return operations && typeof operations === "object"
    ? Object.keys(operations)
    : [];
};

/** An Entity a Command can target: one with at least one Operation. */
export const commandable = (entity: Entity) =>
  operationsOf(entity.support).length > 0;

/**
 * Names for the canvas from Core: every Entity, Device, destination and
 * Automation. Each read is best effort; until it arrives, references show
 * their IDs.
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
      const [entities, devices, destinations, automations] =
        await Promise.allSettled([
          collection<Entity>("/v1/entities"),
          collection<Device>("/v1/devices"),
          collection<NotificationDestination>("/v1/notification-destinations"),
          collection<Automation>("/v1/automations"),
        ]);
      if (!active) {
        return;
      }
      setLoaded({
        backend,
        facts: {
          entities: settled(entities),
          devices: settled(devices),
          destinations: settled(destinations),
          automations: settled(automations).map((automation) => ({
            id: automation.id,
            name: automation.definition.name,
          })),
          automationsLoaded: automations.status === "fulfilled",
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

/**
 * The read view's names for `document`, from the canvas's facts. A child
 * Automation is missing only once the list loaded without it.
 */
export const flowReferences = (
  facts: FlowFacts,
  document: AutomationDocument
): AutomationReferences => {
  const entity = (id: string) => facts.entities.find((item) => item.id === id);
  const childName = (id: string) =>
    facts.automations.find((automation) => automation.id === id)?.name;
  return {
    document,
    entity,
    entityLabel: (id) => {
      const found = entity(id);
      return (
        found &&
        entityLabelText(
          found.name,
          facts.devices.find((device) => device.id === found.device_id)?.name
        )
      );
    },
    destinationName: (id) =>
      facts.destinations.find((destination) => destination.id === id)?.name,
    childName,
    childMissing: (id) => facts.automationsLoaded && !childName(id),
  };
};
