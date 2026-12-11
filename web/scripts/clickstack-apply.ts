import { readFileSync, readdirSync } from "node:fs";
import path from "node:path";

import { mcpServerName } from "./clickstack-dev.ts";
import { opencodeConfigFile } from "./opencode-mcp-config.ts";

// Applies the version-controlled ClickStack content in deployments/clickstack
// to a ClickStack MCP endpoint. Saved searches and dashboards are matched by
// name and updated in place, so rerunning never creates duplicates. Alerts are
// applied only when CLICKSTACK_ALERT_WEBHOOK names an existing webhook. After
// applying, every dashboard tile's query runs once so a broken definition fails
// the run instead of waiting for someone to open the dashboard.

const root = path.resolve(import.meta.dirname, "../..");
const definitionsRoot = path.join(root, "deployments/clickstack");

const requestTimeoutMs = 30_000;
// clickstack_query_tiles spends up to a minute on a whole dashboard, so tile
// validation needs more room than an ordinary metadata call.
const tileQueryTimeoutMs = 90_000;
const hearthTag = "hearth";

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
  tags?: string[] | null;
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

interface AppliedDefinitions {
  created: number;
  ids: Map<string, string>;
  updated: number;
}

interface AlertApplyResult {
  applied: boolean;
  summary: string;
}

interface TileQuerySummary {
  error?: string;
  name?: string;
  status: string;
  tileId: string;
}

interface TileQueryResult {
  tiles?: TileQuerySummary[];
  unknownTileIds?: string[];
  unrunTileIds?: string[];
}

interface CallToolOptions {
  timeoutMs?: number;
}

export type CallTool = <T>(
  tool: string,
  args: Record<string, unknown>,
  options?: CallToolOptions
) => Promise<T>;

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

export const createClient = (
  endpoint: Endpoint,
  timeoutMs = requestTimeoutMs
): CallTool => {
  let nextID = 1;
  return async <T>(
    tool: string,
    args: Record<string, unknown>,
    options?: CallToolOptions
  ): Promise<T> => {
    // Claim the ID before the request so a failed call never reuses it.
    const id = nextID;
    nextID += 1;
    const response = await fetch(endpoint.url, {
      body: JSON.stringify({
        id,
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
      signal: AbortSignal.timeout(options?.timeoutMs ?? timeoutMs),
    });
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

// Resolves "$logs", "$metrics", and "$traces" to the ClickStack source IDs of
// the corresponding kind.
export const resolveSourceReferences = (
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

// Refuses duplicate names before any write, because two definitions with one
// name would create or overwrite the same record twice.
export const assertUniqueNames = (
  kind: string,
  definitions: { name: string }[]
) => {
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

// findStaleDefinitions names every record tagged hearth whose name or display
// name no longer appears in the definitions, so a deleted or renamed
// definition cannot linger invisibly.
export const findStaleDefinitions = (
  records: NamedRecord[],
  definitionNames: Iterable<string>
): string[] => {
  const names = new Set(definitionNames);
  return records
    .filter((record) => record.tags?.includes(hearthTag))
    .filter(
      (record) =>
        !names.has(record.name ?? "") && !names.has(record.displayName ?? "")
    )
    .map((record) => record.name ?? record.displayName ?? record.id);
};

// mergeTileIDs keeps a dashboard's existing tile IDs when a tile keeps its
// name, so updating a definition does not reset the tile's stored state.
export const mergeTileIDs = (
  tiles: DashboardTile[],
  existingTiles: DashboardTile[]
): DashboardTile[] => {
  const tileIDs = new Map(existingTiles.map((tile) => [tile.name, tile.id]));
  return tiles.map((tile) => {
    const tileID = tileIDs.get(tile.name);
    return tileID === undefined ? tile : { ...tile, id: tileID };
  });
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

const countResults = (
  results: ("created" | "updated")[]
): { created: number; updated: number } => ({
  created: results.filter((result) => result === "created").length,
  updated: results.filter((result) => result === "updated").length,
});

const loadNamedRecords = (
  call: CallTool,
  tool: "clickstack_get_dashboard" | "clickstack_get_saved_search"
): Promise<NamedRecord[]> => call<NamedRecord[]>(tool, {});

const applySavedSearches = async (
  call: CallTool,
  definitions: SavedSearchDefinition[],
  existing: NamedRecord[]
): Promise<AppliedDefinitions> => {
  const ids = new Map(existing.map((record) => [record.name ?? "", record.id]));
  const results = await settleNamed(
    "saved search",
    definitions,
    definitions.map(async (definition) => {
      const existingID = ids.get(definition.name);
      const saved = await call<NamedRecord>("clickstack_save_saved_search", {
        ...definition,
        ...(existingID === undefined ? {} : { id: existingID }),
      });
      ids.set(definition.name, saved?.id ?? existingID ?? "");
      return existingID === undefined ? "created" : "updated";
    })
  );
  return { ...countResults(results), ids };
};

const applyDashboards = async (
  call: CallTool,
  definitions: DashboardDefinition[],
  existing: NamedRecord[]
): Promise<AppliedDefinitions> => {
  const ids = new Map(existing.map((record) => [record.name ?? "", record.id]));
  const results = await settleNamed(
    "dashboard",
    definitions,
    definitions.map(async (definition) => {
      const existingID = ids.get(definition.name);
      let { tiles } = definition;
      if (existingID !== undefined) {
        const dashboard = await call<DashboardRecord>(
          "clickstack_get_dashboard",
          { id: existingID }
        );
        tiles = mergeTileIDs(tiles, dashboard.tiles);
      }
      const saved = await call<DashboardRecord>("clickstack_save_dashboard", {
        ...definition,
        ...(existingID === undefined ? {} : { id: existingID }),
        tiles,
      });
      ids.set(definition.name, saved?.id ?? existingID ?? "");
      return existingID === undefined ? "created" : "updated";
    })
  );
  return { ...countResults(results), ids };
};

const loadDashboardDetails = async (
  call: CallTool,
  ids: Map<string, string>
): Promise<Map<string, DashboardRecord>> => {
  const entries = await Promise.all(
    [...ids]
      .filter(([, id]) => id !== "")
      .map(async ([name, id]) => {
        const detail = await call<DashboardRecord>("clickstack_get_dashboard", {
          id,
        });
        return [name, detail] as const;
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

export const applyAlerts = async (
  call: CallTool,
  definitions: AlertDefinition[],
  savedSearchIDs: Map<string, string>,
  dashboards: Map<string, DashboardRecord>,
  webhookName: string | undefined,
  existingAlerts: NamedRecord[]
): Promise<AlertApplyResult> => {
  if (webhookName === undefined || webhookName === "") {
    return {
      applied: false,
      summary: "Alerts skipped (CLICKSTACK_ALERT_WEBHOOK is not set).",
    };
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
  return {
    applied: true,
    summary: `Alerts: ${definitions.length} applied (${created} created, ${updated} updated).`,
  };
};

// Runs every tile query after a dashboard is saved. The query must report a
// result for every tile the saved dashboard defines, and any errored tile fails
// the whole run, because an unqueried tile would otherwise wait for someone to
// open the dashboard. Tiles are requested explicitly so markdown tiles come
// back as skipped too, which keeps the count equal to the saved definition.
export const validateDashboardTiles = async (
  call: CallTool,
  dashboards: Map<string, DashboardRecord>
): Promise<{ dashboards: number; tiles: number }> => {
  const entries = [...dashboards];
  for (const [name, dashboard] of entries) {
    if (
      dashboard.tiles.some((tile) => tile.id === undefined || tile.id === "")
    ) {
      throw new Error(
        `dashboard "${name}" has a tile without an id, so its query cannot be validated`
      );
    }
  }
  const results = await Promise.all(
    entries.map(async ([name, dashboard]) => ({
      expected: dashboard.tiles,
      name,
      result: await call<TileQueryResult>(
        "clickstack_query_tiles",
        {
          dashboardId: dashboard.id,
          tileIds: dashboard.tiles.map((tile) => tile.id),
        },
        { timeoutMs: tileQueryTimeoutMs }
      ),
    }))
  );
  const failures: string[] = [];
  let tiles = 0;
  for (const { expected, name, result } of results) {
    if (!Array.isArray(result?.tiles)) {
      failures.push(
        `dashboard "${name}": clickstack_query_tiles returned no tiles array, so no tile was validated`
      );
      continue;
    }
    const queried = new Map(result.tiles.map((tile) => [tile.tileId, tile]));
    for (const tile of result.tiles) {
      tiles += 1;
      if (tile.status === "error") {
        failures.push(
          `dashboard "${name}" tile "${tile.name || tile.tileId}": ${tile.error ?? "query failed"}`
        );
      }
    }
    const missing = expected.filter((tile) => !queried.has(tile.id ?? ""));
    if (missing.length > 0) {
      failures.push(
        `dashboard "${name}": ${missing.length} of ${expected.length} tiles were not validated: ${missing
          .map((tile) => tile.name || tile.id || "unnamed tile")
          .join(", ")}`
      );
    }
    for (const [field, ids] of [
      ["unknownTileIds", result.unknownTileIds],
      ["unrunTileIds", result.unrunTileIds],
    ] as const) {
      if (ids !== undefined && ids.length > 0) {
        failures.push(
          `dashboard "${name}": ${field} were not validated: ${ids.join(", ")}`
        );
      }
    }
  }
  if (failures.length > 0) {
    throw new Error(
      `${failures.length} dashboard tile(s) failed:\n${failures.join("\n")}`
    );
  }
  return { dashboards: entries.length, tiles };
};

export const assertNoStaleDefinitions = (
  savedSearches: NamedRecord[],
  dashboards: NamedRecord[],
  savedSearchDefinitions: SavedSearchDefinition[],
  dashboardDefinitions: DashboardDefinition[],
  alerts: NamedRecord[],
  alertDefinitions: AlertDefinition[]
) => {
  const stale = [
    ...findStaleDefinitions(
      savedSearches,
      savedSearchDefinitions.map((definition) => definition.name)
    ),
    ...findStaleDefinitions(
      dashboards,
      dashboardDefinitions.map((definition) => definition.name)
    ),
    ...findStaleDefinitions(alerts, [
      ...alertDefinitions.map((definition) => definition.name),
      ...alertDefinitions.map(
        (definition) => definition.displayName ?? definition.name
      ),
    ]),
  ];
  if (stale.length > 0) {
    throw new Error(
      `${stale.length} Hearth ClickStack object(s) have no definition: ${stale.join(", ")}. Delete each in the ClickStack UI under Dashboards, Saved Searches, or Alerts, or restore its JSON definition in deployments/clickstack.`
    );
  }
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

  const [savedSearchRecords, dashboardRecords] = await Promise.all([
    loadNamedRecords(call, "clickstack_get_saved_search"),
    loadNamedRecords(call, "clickstack_get_dashboard"),
  ]);

  const savedSearchResult = await applySavedSearches(
    call,
    savedSearches,
    savedSearchRecords
  );
  const dashboardResult = await applyDashboards(
    call,
    dashboards,
    dashboardRecords
  );
  const dashboardsByName = await loadDashboardDetails(
    call,
    dashboardResult.ids
  );
  const alertRecords = await call<NamedRecord[]>("clickstack_get_alert", {});
  const alertResult = await applyAlerts(
    call,
    alerts,
    savedSearchResult.ids,
    dashboardsByName,
    process.env.CLICKSTACK_ALERT_WEBHOOK,
    alertRecords
  );
  assertNoStaleDefinitions(
    savedSearchRecords,
    dashboardRecords,
    savedSearches,
    dashboards,
    alertRecords,
    alerts
  );
  const validation = await validateDashboardTiles(call, dashboardsByName);

  console.log(
    `Saved searches: ${savedSearches.length} applied (${savedSearchResult.created} created, ${savedSearchResult.updated} updated).`
  );
  console.log(
    `Dashboards: ${dashboards.length} applied (${dashboardResult.created} created, ${dashboardResult.updated} updated).`
  );
  console.log(alertResult.summary);
  console.log(
    `Tile validation: ${validation.tiles} tiles on ${validation.dashboards} dashboards queried successfully.`
  );
};

if (process.argv[1] === import.meta.filename) {
  await main();
}
