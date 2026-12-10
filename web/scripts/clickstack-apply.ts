import { readFileSync, readdirSync } from "node:fs";
import path from "node:path";

import { mcpServerName } from "./clickstack-dev.ts";
import { opencodeConfigFile } from "./opencode-mcp-config.ts";

// Applies the version-controlled ClickStack content in deployments/clickstack
// to a ClickStack MCP endpoint. Saved searches and dashboards are matched by
// name and updated in place, so rerunning never creates duplicates. Alerts are
// applied only when CLICKSTACK_ALERT_WEBHOOK names an existing webhook.

const root = path.resolve(import.meta.dirname, "../..");
const definitionsRoot = path.join(root, "deployments/clickstack");

interface LocalServer {
  headers?: Record<string, string>;
  url?: string;
}

interface LocalConfig {
  mcp?: { servers?: Record<string, LocalServer> };
}

interface McpContent {
  text?: string;
  type?: string;
}

interface McpResult {
  content?: McpContent[];
  isError?: boolean;
}

interface JsonRpcResponse {
  error?: { message?: string };
  result?: McpResult;
}

interface Source {
  id: string;
  kind: string;
}

interface SourcesResponse {
  sources: Source[];
}

interface NamedRecord {
  displayName?: string | null;
  id: string;
  name?: string | null;
}

interface DashboardTile {
  id?: string;
  name: string;
  [key: string]: unknown;
}

interface DashboardRecord extends NamedRecord {
  tiles: DashboardTile[];
}

interface SavedSearchDefinition {
  name: string;
  sourceId: string;
  [key: string]: unknown;
}

interface DashboardDefinition {
  name: string;
  tiles: DashboardTile[];
  [key: string]: unknown;
}

interface AlertDefinition {
  dashboard?: string;
  displayName?: string;
  name: string;
  savedSearch?: string;
  tile?: string;
  [key: string]: unknown;
}

interface Endpoint {
  accessKey: string;
  url: string;
}

interface ApplyResult {
  created: number;
  updated: number;
}

type CallTool = <T>(tool: string, args: Record<string, unknown>) => Promise<T>;

const sourceKinds: Record<string, string> = {
  logs: "log",
  metrics: "metric",
  traces: "trace",
};

const readLocalEndpoint = (): Endpoint => {
  const config = JSON.parse(
    readFileSync(opencodeConfigFile, "utf-8")
  ) as LocalConfig;
  const server = config.mcp?.servers?.[mcpServerName];
  if (server?.url === undefined) {
    throw new Error(
      `No ${mcpServerName} MCP server in ${path.relative(root, opencodeConfigFile)}. Run mise run clickstack-start first.`
    );
  }
  const authorization =
    server.headers?.Authorization ?? server.headers?.authorization;
  const accessKey = authorization?.replace(/^Bearer\s+/iu, "");
  if (accessKey === undefined || accessKey === "") {
    throw new Error(
      `No Authorization header for ${mcpServerName} in ${path.relative(root, opencodeConfigFile)}.`
    );
  }
  return { accessKey, url: server.url };
};

const resolveEndpoint = (): Endpoint => {
  const url = process.env.CLICKSTACK_MCP_URL;
  const accessKey = process.env.CLICKSTACK_ACCESS_KEY;
  if (url !== undefined || accessKey !== undefined) {
    if (url === undefined || accessKey === undefined) {
      throw new Error(
        "Set both CLICKSTACK_MCP_URL and CLICKSTACK_ACCESS_KEY, or neither to use the local MCP config."
      );
    }
    return { accessKey, url };
  }
  return readLocalEndpoint();
};

const parseResponse = (body: string): JsonRpcResponse => {
  const data = body
    .split(/\r?\n/u)
    .filter((line) => line.startsWith("data:"))
    .map((line) => line.slice(5).trim())
    .filter(Boolean);
  const payload = data.length > 0 ? (data.at(-1) ?? "") : body;
  return JSON.parse(payload) as JsonRpcResponse;
};

const createClient = (endpoint: Endpoint): CallTool => {
  let nextID = 1;
  return async <T>(tool: string, args: Record<string, unknown>): Promise<T> => {
    const response = await fetch(endpoint.url, {
      body: JSON.stringify({
        id: nextID,
        jsonrpc: "2.0",
        method: "tools/call",
        params: { arguments: args, name: tool },
      }),
      headers: {
        Accept: "application/json, text/event-stream",
        Authorization: `Bearer ${endpoint.accessKey}`,
        "Content-Type": "application/json",
      },
      method: "POST",
    });
    nextID += 1;
    const body = await response.text();
    if (!response.ok) {
      throw new Error(
        `${tool} returned HTTP ${response.status}: ${body.slice(0, 200)}`
      );
    }
    const message = parseResponse(body);
    if (message.error) {
      throw new Error(`${tool}: ${message.error.message ?? "MCP error"}`);
    }
    const { result } = message;
    const text =
      result?.content
        ?.map((item) => item.text ?? "")
        .join("\n")
        .trim() ?? "";
    if (result?.isError) {
      throw new Error(`${tool}: ${text}`);
    }
    return (text === "" ? undefined : JSON.parse(text)) as T;
  };
};

const readDefinitions = <T>(directory: string): T[] => {
  const full = path.join(definitionsRoot, directory);
  return readdirSync(full)
    .filter((file) => file.endsWith(".json"))
    .toSorted()
    .map(
      (file) => JSON.parse(readFileSync(path.join(full, file), "utf-8")) as T
    );
};

const resolveSourceReferences = (
  value: unknown,
  sourcesByKind: Map<string, string>
): unknown => {
  if (typeof value === "string") {
    const match = /^\$(?<kind>[a-z]+)$/u.exec(value);
    const kindKey = match?.groups?.kind;
    if (kindKey === undefined) {
      return value;
    }
    const kind = sourceKinds[kindKey];
    if (kind === undefined) {
      throw new Error(`Unknown source placeholder ${value}.`);
    }
    const sourceID = sourcesByKind.get(kind);
    if (sourceID === undefined) {
      throw new Error(`No ${kind} source exists for ${value}.`);
    }
    return sourceID;
  }
  if (Array.isArray(value)) {
    return value.map((item) => resolveSourceReferences(item, sourcesByKind));
  }
  if (value && typeof value === "object") {
    return Object.fromEntries(
      Object.entries(value).map(([key, item]) => [
        key,
        resolveSourceReferences(item, sourcesByKind),
      ])
    );
  }
  return value;
};

// assertUniqueNames refuses duplicate names before any write, because two
// definitions with one name would create or overwrite the same record twice.
const assertUniqueNames = (kind: string, definitions: { name: string }[]) => {
  const names = definitions.map((definition) => definition.name);
  const duplicates = names.filter(
    (name, index) => names.indexOf(name) !== index
  );
  if (duplicates.length > 0) {
    throw new Error(
      `Duplicate ${kind} names: ${[...new Set(duplicates)].join(", ")}.`
    );
  }
};

// settleNamed waits for every write in a batch and throws one error naming
// each definition that failed, so a partial run says what landed.
const settleNamed = async <T>(
  kind: string,
  definitions: { name: string }[],
  writes: Promise<T>[]
): Promise<T[]> => {
  const names = definitions.map((definition) => definition.name);
  const settled = await Promise.allSettled(writes);
  const failures = settled.flatMap((result, index) =>
    result.status === "rejected"
      ? [`${kind} "${names[index]}": ${String(result.reason)}`]
      : []
  );
  if (failures.length > 0) {
    throw new Error(
      `${failures.length} of ${names.length} failed:\n${failures.join("\n")}`
    );
  }
  return settled.map((result) => (result as PromiseFulfilledResult<T>).value);
};

const countResults = (results: ("created" | "updated")[]): ApplyResult => ({
  created: results.filter((result) => result === "created").length,
  updated: results.filter((result) => result === "updated").length,
});

const loadSavedSearchIDs = async (
  call: CallTool
): Promise<Map<string, string>> => {
  const searches = await call<NamedRecord[]>("clickstack_get_saved_search", {});
  return new Map(searches.map((search) => [search.name ?? "", search.id]));
};

const applySavedSearches = async (
  call: CallTool,
  definitions: SavedSearchDefinition[]
): Promise<ApplyResult> => {
  const searchIDs = await loadSavedSearchIDs(call);
  const results = await settleNamed(
    "saved search",
    definitions,
    definitions.map(async (definition) => {
      const existingID = searchIDs.get(definition.name);
      const saved = await call<NamedRecord>("clickstack_save_saved_search", {
        ...definition,
        ...(existingID === undefined ? {} : { id: existingID }),
      });
      searchIDs.set(definition.name, saved?.id ?? existingID ?? "");
      return existingID === undefined ? "created" : "updated";
    })
  );
  return countResults(results);
};

const applyDashboards = async (
  call: CallTool,
  definitions: DashboardDefinition[]
): Promise<ApplyResult> => {
  const existingDashboards = await call<NamedRecord[]>(
    "clickstack_get_dashboard",
    {}
  );
  const dashboardIDs = new Map(
    existingDashboards.map((dashboard) => [dashboard.name ?? "", dashboard.id])
  );
  const results = await settleNamed(
    "dashboard",
    definitions,
    definitions.map(async (definition) => {
      const existingID = dashboardIDs.get(definition.name);
      let { tiles } = definition;
      if (existingID !== undefined) {
        const existing = await call<DashboardRecord>(
          "clickstack_get_dashboard",
          { id: existingID }
        );
        const tileIDs = new Map(
          existing.tiles.map((tile) => [tile.name, tile.id])
        );
        tiles = tiles.map((tile) => {
          const tileID = tileIDs.get(tile.name);
          return tileID === undefined ? tile : { ...tile, id: tileID };
        });
      }
      const saved = await call<DashboardRecord>("clickstack_save_dashboard", {
        ...definition,
        ...(existingID === undefined ? {} : { id: existingID }),
        tiles,
      });
      dashboardIDs.set(definition.name, saved?.id ?? existingID ?? "");
      return existingID === undefined ? "created" : "updated";
    })
  );
  return countResults(results);
};

const loadDashboardDetails = async (
  call: CallTool
): Promise<Map<string, DashboardRecord>> => {
  const dashboards = await call<NamedRecord[]>("clickstack_get_dashboard", {});
  const entries = await Promise.all(
    dashboards
      .filter((dashboard) => dashboard.name)
      .map(async (dashboard) => {
        const detail = await call<DashboardRecord>("clickstack_get_dashboard", {
          id: dashboard.id,
        });
        return [dashboard.name ?? "", detail] as const;
      })
  );
  return new Map(entries);
};

const buildAlertPayload = (
  definition: AlertDefinition,
  webhookID: string,
  savedSearchIDs: Map<string, string>,
  dashboards: Map<string, DashboardRecord>
): Record<string, unknown> => {
  const {
    dashboard: dashboardName,
    savedSearch: savedSearchName,
    tile: tileName,
    ...rest
  } = definition;
  const payload: Record<string, unknown> = {
    ...rest,
    channels: [{ type: "webhook", webhookId: webhookID }],
    displayName: definition.displayName ?? definition.name,
  };
  if (savedSearchName !== undefined) {
    const savedSearchID = savedSearchIDs.get(savedSearchName);
    if (savedSearchID === undefined) {
      throw new Error(
        `Alert "${definition.name}" references missing saved search "${savedSearchName}".`
      );
    }
    return {
      ...payload,
      savedSearchId: savedSearchID,
      source: "saved_search",
    };
  }
  if (dashboardName === undefined || tileName === undefined) {
    throw new Error(
      `Alert "${definition.name}" needs a saved search or a dashboard and tile.`
    );
  }
  const dashboard = dashboards.get(dashboardName);
  const tile = dashboard?.tiles.find((item) => item.name === tileName);
  if (dashboard === undefined || tile?.id === undefined) {
    throw new Error(
      `Alert "${definition.name}" references missing tile "${tileName}" on dashboard "${dashboardName}".`
    );
  }
  return {
    ...payload,
    dashboardId: dashboard.id,
    source: "tile",
    tileId: tile.id,
  };
};

const applyAlerts = async (
  call: CallTool,
  definitions: AlertDefinition[],
  savedSearchIDs: Map<string, string>,
  dashboards: Map<string, DashboardRecord>
): Promise<string> => {
  const webhookName = process.env.CLICKSTACK_ALERT_WEBHOOK;
  if (webhookName === undefined || webhookName === "") {
    return "Alerts skipped (CLICKSTACK_ALERT_WEBHOOK is not set).";
  }
  const webhooks = await call<NamedRecord[]>("clickstack_get_webhook", {});
  const webhook = webhooks.find((item) => item.name === webhookName);
  if (webhook === undefined) {
    // An explicitly named webhook that is missing is a deployment mistake, not
    // a reason to leave alerts silently off.
    throw new Error(
      `Webhook "${webhookName}" named by CLICKSTACK_ALERT_WEBHOOK was not found.`
    );
  }
  const existingAlerts = await call<NamedRecord[]>("clickstack_get_alert", {});
  const alertIDs = new Map<string, string>();
  for (const alert of existingAlerts) {
    if (alert.displayName) {
      alertIDs.set(alert.displayName, alert.id);
    }
    if (alert.name) {
      alertIDs.set(alert.name, alert.id);
    }
  }
  const results = await settleNamed(
    "alert",
    definitions,
    definitions.map(async (definition) => {
      const displayName = definition.displayName ?? definition.name;
      const existingID =
        alertIDs.get(displayName) ?? alertIDs.get(definition.name);
      const payload = buildAlertPayload(
        definition,
        webhook.id,
        savedSearchIDs,
        dashboards
      );
      if (existingID !== undefined) {
        payload.id = existingID;
      }
      await call("clickstack_save_alert", payload);
      return existingID === undefined ? "created" : "updated";
    })
  );
  const { created, updated } = countResults(results);
  return `Alerts: ${definitions.length} applied (${created} created, ${updated} updated).`;
};

const main = async () => {
  const endpoint = resolveEndpoint();
  const call = createClient(endpoint);
  console.log(`ClickStack apply: ${endpoint.url}`);

  const { sources } = await call<SourcesResponse>(
    "clickstack_list_sources",
    {}
  );
  const sourcesByKind = new Map(
    sources.map((source) => [source.kind, source.id])
  );

  const savedSearches = readDefinitions<SavedSearchDefinition>(
    "saved-searches"
  ).map(
    (definition) =>
      resolveSourceReferences(
        definition,
        sourcesByKind
      ) as SavedSearchDefinition
  );
  const dashboards = readDefinitions<DashboardDefinition>("dashboards").map(
    (definition) =>
      resolveSourceReferences(definition, sourcesByKind) as DashboardDefinition
  );
  const alerts = readDefinitions<AlertDefinition>("alerts");

  assertUniqueNames("saved search", savedSearches);
  assertUniqueNames("dashboard", dashboards);
  assertUniqueNames("alert", alerts);
  const savedSearchResult = await applySavedSearches(call, savedSearches);
  const savedSearchIDs = await loadSavedSearchIDs(call);
  const dashboardResult = await applyDashboards(call, dashboards);
  const dashboardsByName = await loadDashboardDetails(call);
  const alertSummary = await applyAlerts(
    call,
    alerts,
    savedSearchIDs,
    dashboardsByName
  );

  console.log(
    `Saved searches: ${savedSearches.length} applied (${savedSearchResult.created} created, ${savedSearchResult.updated} updated).`
  );
  console.log(
    `Dashboards: ${dashboards.length} applied (${dashboardResult.created} created, ${dashboardResult.updated} updated).`
  );
  console.log(alertSummary);
};

await main();
