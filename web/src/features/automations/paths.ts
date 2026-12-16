/**
 * Where an Automation lives in the app: the household page under
 * `/automations`, and the Development pages under `/development/automations`.
 */

/** The household list of Automations. */
export const automationsPath = "/automations";
export const newAutomationPath = "/automations/new";

/** An Automation's household page, optionally with one retained Run or Skip drawn. */
export const automationPath = (id: string, historyId?: string): string =>
  `/automations/${encodeURIComponent(id)}${
    historyId ? `?history_id=${encodeURIComponent(historyId)}` : ""
  }`;

/** The Development list of Automations. */
export const developmentAutomationsPath = "/development/automations";

/** The Development page for a new draft. */
export const developmentNewAutomationPath = "/development/automations/new";

/** An Automation's Development page, optionally with one retained entry selected. */
export const developmentAutomationPath = (
  id: string,
  historyId?: string
): string =>
  `/development/automations/${encodeURIComponent(id)}${
    historyId ? `?history_id=${encodeURIComponent(historyId)}` : ""
  }`;
