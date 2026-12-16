import { useQuery } from "@tanstack/react-query";
import type { QueryClient, UseQueryResult } from "@tanstack/react-query";
import { useMemo } from "react";

import { useBaseUrlVersion } from "../../../api/client";
import {
  allDevicesOptions,
  allEntitiesOptions,
  allNotificationDestinationsOptions,
} from "../../../api/collection-queries";
import type { Device, Entity } from "../../../api/types";
import { allAutomationsOptions } from "../automation-queries";
import { entityLabelText } from "../automation-read";
import type { AutomationReferences } from "../automation-references";
import type { AutomationDocument } from "../document";
import { getOperationParametersSchema } from "../operation-parameters";

/** Core data the canvas uses to label references and offer valid Operations. */
export interface FlowFacts {
  entities: readonly Entity[];
  devices: readonly Device[];
  destinations: readonly { id: string; name: string }[];
  automations: readonly { id: string; name: string }[];
  /** Whether the Automations list arrived, so an absent child is missing. */
  automationsLoaded: boolean;
}

/** The Operations an Entity's catalog support allows; none for a sensor. */
export const operationsOf = (support: Record<string, unknown> | undefined) => {
  const operations = support?.operations;
  return operations && typeof operations === "object"
    ? Object.keys(operations)
    : [];
};

/** A Command a new Action can start with, valid as written. */
export interface CommandStart {
  entityId: string;
  operation: string;
  parameters: Record<string, unknown>;
}

/**
 * Parameters valid for any Entity of the type: none required, or each
 * required one a boolean (true) or a constant. An enum is not enough: a
 * device may support only some of its values (a thermostat's modes), and a
 * schema with alternatives needs more than one field.
 */
const startingParameters = (
  schema: Record<string, unknown> | undefined
): Record<string, unknown> | undefined => {
  if (
    !schema ||
    schema.type !== "object" ||
    ["oneOf", "anyOf", "allOf", "if"].some((key) => key in schema)
  ) {
    return undefined;
  }
  const properties = (schema.properties ?? {}) as Record<
    string,
    Record<string, unknown>
  >;
  const required = Array.isArray(schema.required)
    ? (schema.required as string[])
    : [];
  const parameters: Record<string, unknown> = {};
  for (const name of required) {
    const property = properties[name] ?? {};
    if (property.type === "boolean") {
      parameters[name] = true;
    } else if ("const" in property) {
      parameters[name] = property.const;
    } else {
      return undefined;
    }
  }
  return parameters;
};

/**
 * The first Entity, power ones first, with an Operation whose parameters
 * can start valid; none means + offers no Action.
 */
const isPower = (entity: Entity) => entity.type.endsWith(".power/v1");

export const commandStart = (
  entities: readonly Entity[]
): CommandStart | undefined => {
  const ordered = [
    ...entities.filter(isPower),
    ...entities.filter((entity) => !isPower(entity)),
  ];
  for (const entity of ordered) {
    for (const operation of operationsOf(entity.support)) {
      const parameters = startingParameters(
        getOperationParametersSchema(entity.type, operation)
      );
      if (parameters) {
        return { entityId: entity.id, operation, parameters };
      }
    }
  }
  return undefined;
};

/** Read the graph's existing names when Save opens, without starting new requests. */
export const cachedFlowFacts = (
  client: QueryClient,
  backend: number
): FlowFacts => {
  const automations = client.getQueryData(
    allAutomationsOptions(backend).queryKey
  );
  return {
    entities:
      client.getQueryData(allEntitiesOptions(backend).queryKey)?.items ?? [],
    devices:
      client.getQueryData(allDevicesOptions(backend).queryKey)?.items ?? [],
    destinations:
      client.getQueryData(allNotificationDestinationsOptions(backend).queryKey)
        ?.items ?? [],
    automations:
      automations?.items?.map(({ id, definition }) => ({
        id,
        name: definition.name,
      })) ?? [],
    automationsLoaded: Boolean(automations),
  };
};

/** An Entity a Command can target: one with at least one Operation. */
export const commandable = (entity: Entity) =>
  operationsOf(entity.support).length > 0;

// Cached rows during or after a failed refresh cannot establish available
// choices or prove that a child Automation is missing.
const currentData = <T>(query: UseQueryResult<T>) =>
  query.isSuccess && !query.isFetching ? query.data : undefined;

/**
 * Names for the canvas from Core: every Entity, Device, destination and
 * Automation. Each read is best effort; until it arrives, references show
 * their IDs.
 */
export const useFlowFacts = (): FlowFacts => {
  const backend = useBaseUrlVersion();
  const entities = currentData(
    useQuery({ ...allEntitiesOptions(backend), retryOnMount: true })
  );
  const devices = currentData(
    useQuery({ ...allDevicesOptions(backend), retryOnMount: true })
  );
  const destinations = currentData(
    useQuery({
      ...allNotificationDestinationsOptions(backend),
      retryOnMount: true,
    })
  );
  const automations = currentData(
    useQuery({ ...allAutomationsOptions(backend), retryOnMount: true })
  );
  return useMemo(
    () => ({
      entities: entities?.items ?? [],
      devices: devices?.items ?? [],
      destinations: destinations?.items ?? [],
      automations:
        automations?.items.map(({ id, definition }) => ({
          id,
          name: definition.name,
        })) ?? [],
      automationsLoaded: Boolean(automations),
    }),
    [entities, devices, destinations, automations]
  );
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
