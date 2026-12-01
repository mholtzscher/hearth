import { automationJsonSource } from "../../api/automation-json";
import type {
  AutomationDefinition,
  AutomationHistoryEntry,
} from "../../api/types";
import type { AutomationDocument } from "./document";

/** A part's exact source from Core, or plain JSON for one built locally. */
const exactOrPlain = (value: object): string => {
  try {
    return automationJsonSource(value);
  } catch {
    return JSON.stringify(value);
  }
};

/**
 * The definition a history entry is drawn on: a Run's own snapshot; for a
 * Skip, which keeps no snapshot, the given document when it is the revision the
 * Skip matched, else only what the Skip retains (its matched Triggers and the
 * admission Conditions it decided on).
 */
export const drawnDocument = (
  document: AutomationDocument,
  entry: AutomationHistoryEntry | undefined,
  revision: number | undefined
): {
  document: AutomationDocument;
  stepsOmitted: boolean;
  validate: boolean;
} => {
  if (!entry) {
    return { document, stepsOmitted: false, validate: true };
  }
  if (entry.kind === "run") {
    return {
      document: {
        source: automationJsonSource(entry.run.snapshot),
        definition: entry.run.snapshot,
      },
      stepsOmitted: false,
      validate: true,
    };
  }
  const { skip } = entry;
  if (revision === skip.revision) {
    return { document, stepsOmitted: false, validate: true };
  }
  const decision = skip.condition_decision;
  const definition: AutomationDefinition = {
    name: skip.automation_name,
    enabled: true,
    triggers: skip.matched_triggers,
    ...(decision.mode === "not_configured"
      ? {}
      : { conditions: decision.snapshot }),
    steps: [],
  };
  // Core retained this evidence; it is not an authored definition to validate,
  // edit or save. Its source joins the exact sources of the parts Core sent.
  const conditions =
    decision.mode === "not_configured"
      ? ""
      : `,"conditions":${exactOrPlain(decision.snapshot)}`;
  const source = `{"name":${JSON.stringify(skip.automation_name)},"enabled":true,"triggers":[${skip.matched_triggers
    .map(exactOrPlain)
    .join(",")}]${conditions},"steps":[]}`;
  return {
    document: { source, definition },
    stepsOmitted: true,
    validate: false,
  };
};
