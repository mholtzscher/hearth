import { useEffect, useState } from "react";

import { automationJsonSource } from "../../api/automation-json";
import { getAutomation } from "../../api/automations";
import { ApiError, useBaseUrlVersion } from "../../api/client";
import type { NotificationDestination } from "../../api/notifications";
import type { AutomationStep, Device, Entity } from "../../api/types";
import { entityLabelText } from "./automation-read";
import type { ReadReferences } from "./automation-read";
import {
  automationEntityIds,
  describeAutomationSteps,
} from "./definition-tree";
import { readAutomationDocument } from "./document";
import type { AutomationDocument } from "./document";
import { collection } from "./resources";

type ChildStatus =
  | { status: "loading" }
  | { status: "missing" }
  | { status: "error" }
  | { status: "ready"; name: string };

const referencedChildren = (steps: AutomationStep[]): string[] => {
  const ids = new Set<string>();
  const visit = (sequence: AutomationStep[]) => {
    for (const step of sequence) {
      if (step.kind === "sub_automation") {
        ids.add(step.automation_id);
      }
      if (step.kind === "if") {
        visit(step.then);
        if (step.else) {
          visit(step.else);
        }
      }
      if (step.kind === "choose") {
        for (const branch of step.branches) {
          visit(branch.steps);
        }
        if (step.default) {
          visit(step.default);
        }
      }
    }
  };
  visit(steps);
  return [...ids];
};

/** The read view's names, plus the Entities they come from for household wording. */
export interface AutomationReferences extends ReadReferences {
  /** The loaded Entity, in household units, or undefined while unknown. */
  entity: (id: string) => Entity | undefined;
}

/**
 * Names for the Entities, destinations and child Automations a definition
 * references, read from Core. Each lookup is best effort: until it arrives, or
 * if it fails, the reference shows its ID.
 */
export const useAutomationReferences = (
  document: AutomationDocument,
  entityLabels?: ReadonlyMap<string, string>
): AutomationReferences => {
  const [childNamesState, setChildNamesState] = useState<{
    key: string;
    names: Record<string, ChildStatus>;
  } | null>(null);
  const [referenceNames, setReferenceNames] = useState<{
    key: string;
    entities: Entity[];
    devices: Device[];
    destinations: NotificationDestination[];
  } | null>(null);
  const backend = useBaseUrlVersion();
  const childIdsKey = JSON.stringify(
    referencedChildren(document.definition.steps)
  );
  const childrenKey = `${backend}:${childIdsKey}`;
  const childIds: string[] = JSON.parse(childIdsKey);
  const childNames: Record<string, ChildStatus> =
    childNamesState?.key === childrenKey
      ? childNamesState.names
      : Object.fromEntries(
          childIds.map((id) => [id, { status: "loading" as const }])
        );
  const needsEntityNames =
    !entityLabels && automationEntityIds(document.definition).length > 0;
  const needsDestinationNames =
    describeAutomationSteps(document.definition.steps).notificationCount > 0;
  const referenceKey = `${backend}:${needsEntityNames}:${needsDestinationNames}`;
  const referenceNamesForRender =
    referenceNames?.key === referenceKey
      ? referenceNames
      : { entities: [], devices: [], destinations: [] };
  const { entities, devices, destinations } = referenceNamesForRender;
  useEffect(() => {
    const controller = new AbortController();
    const ids: string[] = JSON.parse(childIdsKey);
    const initialNames: Record<string, ChildStatus> = Object.fromEntries(
      ids.map((id) => [id, { status: "loading" as const }])
    );
    const update = (id: string, status: ChildStatus) => {
      setChildNamesState((previous) => {
        const names =
          previous?.key === childrenKey ? previous.names : initialNames;
        return { key: childrenKey, names: { ...names, [id]: status } };
      });
    };
    const load = async (id: string) => {
      try {
        const value = await getAutomation(id, controller.signal);
        const valid = readAutomationDocument(
          automationJsonSource(value.definition)
        );
        if (!controller.signal.aborted) {
          update(id, { status: "ready", name: valid.definition.name });
        }
      } catch (error) {
        if (!controller.signal.aborted) {
          update(id, {
            status:
              error instanceof ApiError && error.status === 404
                ? "missing"
                : "error",
          });
        }
      }
    };
    for (const id of ids) {
      void load(id);
    }
    return () => controller.abort();
  }, [childIdsKey, childrenKey]);
  useEffect(() => {
    let active = true;
    const load = async () => {
      const [entityValues, deviceValues, destinationValues] = await Promise.all(
        [
          needsEntityNames
            ? collection<Entity>("/v1/entities").catch((): Entity[] => [])
            : Promise.resolve<Entity[]>([]),
          needsEntityNames
            ? collection<Device>("/v1/devices").catch((): Device[] => [])
            : Promise.resolve<Device[]>([]),
          needsDestinationNames
            ? collection<NotificationDestination>(
                "/v1/notification-destinations"
              ).catch((): NotificationDestination[] => [])
            : Promise.resolve<NotificationDestination[]>([]),
        ]
      );
      if (active) {
        setReferenceNames({
          key: referenceKey,
          entities: entityValues,
          devices: deviceValues,
          destinations: destinationValues,
        });
      }
    };
    // Names are best effort: a failed read leaves each reference labeled by its ID.
    void load();
    return () => {
      active = false;
    };
  }, [needsDestinationNames, needsEntityNames, referenceKey]);
  return {
    document,
    entity: (id) => entities.find((item) => item.id === id),
    entityLabel: (id) => {
      if (entityLabels) {
        return entityLabels.get(id);
      }
      const found = entities.find((item) => item.id === id);
      return (
        found &&
        entityLabelText(
          found.name,
          devices.find((item) => item.id === found.device_id)?.name
        )
      );
    },
    destinationName: (id) => destinations.find((item) => item.id === id)?.name,
    childName: (id) => {
      const state = childNames[id];
      return state?.status === "ready" ? state.name : undefined;
    },
    childMissing: (id) => childNames[id]?.status === "missing",
  };
};
