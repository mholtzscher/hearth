import { useQuery } from "@tanstack/react-query";
import { useEffect, useState } from "react";

import { automationJsonSource } from "../../api/automation-json";
import { getAutomation } from "../../api/automations";
import { ApiError, useBaseUrlVersion } from "../../api/client";
import { allNotificationDestinationsOptions } from "../../api/collection-queries";
import type { Entity } from "../../api/types";
import type { ReadReferences } from "./automation-read";
import { useAutomationEntityReferences } from "./automation-requests";
import {
  automationEntityIds,
  describeAutomationSteps,
} from "./definition-tree";
import { readAutomationDocument } from "./document";
import type { AutomationDocument } from "./document";

// Only a confirmed 404 is missing; pending or unavailable names fall back to IDs.
type ChildName = string | null | undefined;

const readChildName = async (
  id: string,
  signal: AbortSignal
): Promise<ChildName> => {
  try {
    const { definition } = await getAutomation(id, signal);
    return readAutomationDocument(automationJsonSource(definition)).definition
      .name;
  } catch (error) {
    return error instanceof ApiError && error.status === 404 ? null : undefined;
  }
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
    names: Record<string, ChildName>;
  } | null>(null);
  const backend = useBaseUrlVersion();
  const { rows, notificationCount } = describeAutomationSteps(
    document.definition.steps
  );
  const children = new Set<string>();
  for (const row of rows) {
    if (row.type === "step" && row.step.kind === "sub_automation") {
      children.add(row.step.automation_id);
    }
  }
  const childIdsKey = JSON.stringify([...children]);
  const childrenKey = `${backend}:${childIdsKey}`;
  const childNames =
    childNamesState?.key === childrenKey ? childNamesState.names : {};
  const { entities, labels } = useAutomationEntityReferences(
    entityLabels ? [] : automationEntityIds(document.definition, rows)
  );
  const { data: destinations } = useQuery({
    ...allNotificationDestinationsOptions(backend),
    enabled: notificationCount > 0,
  });
  useEffect(() => {
    const controller = new AbortController();
    const ids: string[] = JSON.parse(childIdsKey);
    const load = async (id: string) => {
      const name = await readChildName(id, controller.signal);
      if (!controller.signal.aborted) {
        setChildNamesState((previous) => {
          const names = previous?.key === childrenKey ? previous.names : {};
          return { key: childrenKey, names: { ...names, [id]: name } };
        });
      }
    };
    for (const id of ids) {
      void load(id);
    }
    return () => controller.abort();
  }, [childIdsKey, childrenKey]);
  return {
    document,
    entity: (id) => entities?.items.find((item) => item.id === id),
    entityLabel: (id) => (entityLabels ?? labels).get(id),
    destinationName: (id) =>
      destinations?.items.find((item) => item.id === id)?.name,
    childName: (id) => childNames[id] ?? undefined,
    childMissing: (id) => childNames[id] === null,
  };
};
