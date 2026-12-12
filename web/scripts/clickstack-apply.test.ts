import { describe, expect, it } from "vitest";

import {
  applyAlerts,
  assertNoStaleDefinitions,
  assertUniqueNames,
  findStaleDefinitions,
  mergeTileIDs,
  resolveSourceReferences,
  validateDashboardTiles,
} from "./clickstack-apply.ts";
import type { CallTool } from "./clickstack-apply.ts";

const sources = new Map([
  ["log", "src_logs"],
  ["metric", "src_metrics"],
  ["trace", "src_traces"],
]);

const fakeCaller = (responses: Record<string, unknown>) => {
  const calls: { args: Record<string, unknown>; tool: string }[] = [];
  const call: CallTool = <T>(tool: string, args: Record<string, unknown>) => {
    calls.push({ args, tool });
    if (!(tool in responses)) {
      return Promise.reject(new Error(`unexpected tool ${tool}`));
    }
    return Promise.resolve(responses[tool] as T);
  };
  return { call, calls };
};

describe("ClickStack definitions", () => {
  describe(resolveSourceReferences, () => {
    it("resolves every placeholder, including nested values", () => {
      expect(
        resolveSourceReferences(
          {
            queries: ["$logs", "$traces"],
            select: "$metrics",
            unchanged: "Timestamp DESC",
          },
          sources
        )
      ).toStrictEqual({
        queries: ["src_logs", "src_traces"],
        select: "src_metrics",
        unchanged: "Timestamp DESC",
      });
    });

    it("rejects an unknown placeholder", () => {
      expect(() => resolveSourceReferences("$events", sources)).toThrow(
        "Unknown source placeholder $events."
      );
    });

    it("rejects a placeholder with no source of that kind", () => {
      expect(() =>
        resolveSourceReferences("$logs", new Map([["metric", "src_metrics"]]))
      ).toThrow("No log source exists for $logs.");
    });
  });

  describe(assertUniqueNames, () => {
    it("accepts distinct names", () => {
      expect(() =>
        assertUniqueNames("dashboard", [
          { name: "Hearth health" },
          { name: "Hearth outcomes" },
        ])
      ).not.toThrow();
    });

    it("names every duplicate", () => {
      expect(() =>
        assertUniqueNames("saved search", [
          { name: "Command traces" },
          { name: "Command traces" },
          { name: "Error logs" },
          { name: "Error logs" },
        ])
      ).toThrow("Duplicate saved search names: Command traces, Error logs.");
    });
  });

  describe(mergeTileIDs, () => {
    it("keeps an existing tile ID by name and leaves new tiles without one", () => {
      const existing = [
        { id: "tile_core", name: "Core ready" },
        { id: "tile_removed", name: "Removed" },
      ];
      const definitions = [
        { name: "Core ready", x: 0 },
        { name: "Commands by status", x: 8 },
      ];

      expect(mergeTileIDs(definitions, existing)).toStrictEqual([
        { id: "tile_core", name: "Core ready", x: 0 },
        { name: "Commands by status", x: 8 },
      ]);
      expect(definitions[0]).toStrictEqual({ name: "Core ready", x: 0 });
    });
  });

  describe(findStaleDefinitions, () => {
    it("reports only hearth-tagged records outside the definitions", () => {
      expect(
        findStaleDefinitions(
          [
            { id: "ss_1", name: "Command traces", tags: ["hearth"] },
            { id: "ss_2", name: "Retired search", tags: ["hearth"] },
            { id: "ss_3", name: "Someone else's", tags: [] },
          ],
          ["Command traces"]
        )
      ).toStrictEqual(["Retired search"]);
    });
  });

  describe(validateDashboardTiles, () => {
    const dashboard = {
      id: "dash_health",
      name: "Hearth health",
      tiles: [
        { id: "tile_core", name: "Core ready" },
        { id: "tile_outbox", name: "Outbox backlog" },
      ],
    };
    const dashboards = new Map([["Hearth health", dashboard]]);

    it("queries every saved tile explicitly and accepts healthy results", async () => {
      const { call, calls } = fakeCaller({
        clickstack_query_tiles: {
          summary: { error: 0, ok: 2, skipped: 0, total: 2 },
          tiles: [
            { name: "Core ready", status: "ok", tileId: "tile_core" },
            { name: "Outbox backlog", status: "ok", tileId: "tile_outbox" },
          ],
        },
      });

      await expect(
        validateDashboardTiles(call, dashboards)
      ).resolves.toStrictEqual({ dashboards: 1, tiles: 2 });
      expect(calls).toStrictEqual([
        {
          args: {
            dashboardId: "dash_health",
            tileIds: ["tile_core", "tile_outbox"],
          },
          tool: "clickstack_query_tiles",
        },
      ]);
    });

    it("fails and names a tile whose query errored", async () => {
      const { call } = fakeCaller({
        clickstack_query_tiles: {
          summary: { error: 1, ok: 1, skipped: 0, total: 2 },
          tiles: [
            { name: "Core ready", status: "ok", tileId: "tile_core" },
            {
              error: "unknown identifier hearth.core.ready",
              name: "Outbox backlog",
              status: "error",
              tileId: "tile_outbox",
            },
          ],
        },
      });

      await expect(validateDashboardTiles(call, dashboards)).rejects.toThrow(
        'dashboard "Hearth health" tile "Outbox backlog": unknown identifier hearth.core.ready'
      );
    });

    it("fails when the response has no tiles field", async () => {
      const { call } = fakeCaller({ clickstack_query_tiles: {} });

      await expect(validateDashboardTiles(call, dashboards)).rejects.toThrow(
        'dashboard "Hearth health": clickstack_query_tiles returned no tiles array, so no tile was validated'
      );
    });

    it("fails when the response has fewer tiles than the saved dashboard", async () => {
      const { call } = fakeCaller({
        clickstack_query_tiles: {
          tiles: [{ name: "Core ready", status: "ok", tileId: "tile_core" }],
        },
      });

      await expect(validateDashboardTiles(call, dashboards)).rejects.toThrow(
        'dashboard "Hearth health": 1 of 2 tiles were not validated: Outbox backlog'
      );
    });

    it("fails when the response is an empty tile list", async () => {
      const { call } = fakeCaller({
        clickstack_query_tiles: { tiles: [] },
      });

      await expect(validateDashboardTiles(call, dashboards)).rejects.toThrow(
        'dashboard "Hearth health": 2 of 2 tiles were not validated: Core ready, Outbox backlog'
      );
    });
  });

  describe(assertNoStaleDefinitions, () => {
    it("names every stale definition and how to remove it", () => {
      expect(() =>
        assertNoStaleDefinitions(
          [
            {
              id: "ss_old",
              name: "Adapter connection failures",
              tags: ["hearth"],
            },
            { id: "ss_kept", name: "Command traces", tags: ["hearth"] },
          ],
          [{ id: "dash_old", name: "Retired dashboard", tags: ["hearth"] }],
          [{ name: "Command traces", sourceId: "src_logs" }],
          [],
          [{ id: "alert_old", displayName: "Old alert", tags: ["hearth"] }],
          []
        )
      ).toThrow(
        "3 Hearth ClickStack object(s) have no definition: Adapter connection failures, Retired dashboard, Old alert. Delete each in the ClickStack UI under Dashboards, Saved Searches, or Alerts, or restore its JSON definition in deployments/clickstack."
      );
    });

    it("accepts an empty stale set", () => {
      expect(() =>
        assertNoStaleDefinitions(
          [{ id: "ss_kept", name: "Command traces", tags: ["hearth"] }],
          [],
          [{ name: "Command traces", sourceId: "src_logs" }],
          [],
          [],
          []
        )
      ).not.toThrow();
    });
  });

  describe(applyAlerts, () => {
    const definition = {
      displayName: "Span fault spike",
      interval: "5m",
      name: "Hearth: Span fault spike",
      note: "More than 20 spans with Error status in five minutes.",
      numConsecutiveWindows: 1,
      renotifyIntervalMinutes: 240,
      savedSearch: "Span faults",
      tags: ["hearth"],
      threshold: 20,
      thresholdType: "above_exclusive",
    };
    const savedSearchIDs = new Map([["Span faults", "ss_faults"]]);
    const tileDefinition = {
      dashboard: "Hearth health",
      displayName: "Core not ready",
      interval: "1m",
      name: "Hearth: Core not ready",
      numConsecutiveWindows: 2,
      threshold: 1,
      thresholdType: "below",
      tile: "Core ready",
    };
    const tileDashboards = new Map([
      [
        "Hearth health",
        {
          id: "dash_health",
          name: "Hearth health",
          tiles: [
            { id: "tile_outbox", name: "Outbox backlog" },
            { id: "tile_core", name: "Core ready" },
          ],
        },
      ],
    ]);
    const dashboards = new Map();

    it("skips every call when no webhook is configured", async () => {
      const { call, calls } = fakeCaller({});

      await expect(
        applyAlerts(
          call,
          [definition],
          savedSearchIDs,
          dashboards,
          undefined,
          []
        )
      ).resolves.toStrictEqual({
        applied: false,
        summary: "Alerts skipped (CLICKSTACK_ALERT_WEBHOOK is not set).",
      });
      expect(calls).toStrictEqual([]);
    });

    it("treats an empty webhook name as unset", async () => {
      const { call, calls } = fakeCaller({});

      await expect(
        applyAlerts(call, [definition], savedSearchIDs, dashboards, "", [])
      ).resolves.toStrictEqual({
        applied: false,
        summary: "Alerts skipped (CLICKSTACK_ALERT_WEBHOOK is not set).",
      });
      expect(calls).toStrictEqual([]);
    });

    it("fails when the named webhook does not exist", async () => {
      const { call, calls } = fakeCaller({
        clickstack_get_webhook: [{ id: "wh_other", name: "other" }],
      });

      await expect(
        applyAlerts(
          call,
          [definition],
          savedSearchIDs,
          dashboards,
          "missing",
          []
        )
      ).rejects.toThrow(
        'Webhook "missing" named by CLICKSTACK_ALERT_WEBHOOK was not found.'
      );
      expect(calls.map((entry) => entry.tool)).toStrictEqual([
        "clickstack_get_webhook",
      ]);
    });

    it("saves an alert through the named webhook", async () => {
      const { call, calls } = fakeCaller({
        clickstack_get_webhook: [{ id: "wh_alerts", name: "hearth-alerts" }],
        clickstack_save_alert: {},
      });

      await expect(
        applyAlerts(
          call,
          [definition],
          savedSearchIDs,
          dashboards,
          "hearth-alerts",
          []
        )
      ).resolves.toStrictEqual({
        applied: true,
        summary: "Alerts: 1 applied (1 created, 0 updated).",
      });
      expect(calls.map((entry) => entry.tool)).toStrictEqual([
        "clickstack_get_webhook",
        "clickstack_save_alert",
      ]);
      const { savedSearch, ...rest } = definition;
      expect(calls[1]?.args).toStrictEqual({
        ...rest,
        channels: [{ type: "webhook", webhookId: "wh_alerts" }],
        displayName: "Span fault spike",
        savedSearchId: "ss_faults",
        source: "saved_search",
      });
    });

    it("resolves the named tile even when it is not first", async () => {
      const { call, calls } = fakeCaller({
        clickstack_get_webhook: [{ id: "wh_alerts", name: "hearth-alerts" }],
        clickstack_save_alert: {},
      });

      await expect(
        applyAlerts(
          call,
          [tileDefinition],
          new Map(),
          tileDashboards,
          "hearth-alerts",
          []
        )
      ).resolves.toStrictEqual({
        applied: true,
        summary: "Alerts: 1 applied (1 created, 0 updated).",
      });
      const { dashboard, tile, ...rest } = tileDefinition;
      expect(calls[1]?.args).toStrictEqual({
        ...rest,
        channels: [{ type: "webhook", webhookId: "wh_alerts" }],
        dashboardId: "dash_health",
        displayName: "Core not ready",
        source: "tile",
        tileId: "tile_core",
      });
    });

    it("rejects a missing tile without saving an alert", async () => {
      const { call, calls } = fakeCaller({
        clickstack_get_webhook: [{ id: "wh_alerts", name: "hearth-alerts" }],
      });

      await expect(
        applyAlerts(
          call,
          [{ ...tileDefinition, tile: "Missing" }],
          new Map(),
          tileDashboards,
          "hearth-alerts",
          []
        )
      ).rejects.toThrow(
        'Alert "Hearth: Core not ready" references missing tile "Missing" on dashboard "Hearth health".'
      );
      expect(calls.map((entry) => entry.tool)).toStrictEqual([
        "clickstack_get_webhook",
      ]);
    });

    it("updates an existing alert in place", async () => {
      const { call, calls } = fakeCaller({
        clickstack_get_webhook: [{ id: "wh_alerts", name: "hearth-alerts" }],
        clickstack_save_alert: {},
      });

      await expect(
        applyAlerts(
          call,
          [definition],
          savedSearchIDs,
          dashboards,
          "hearth-alerts",
          [
            {
              displayName: "Span fault spike",
              id: "alert_existing",
              name: "Hearth: Span fault spike",
            },
          ]
        )
      ).resolves.toStrictEqual({
        applied: true,
        summary: "Alerts: 1 applied (0 created, 1 updated).",
      });
      expect(calls[1]?.tool).toBe("clickstack_save_alert");
      expect(calls[1]?.args).toMatchObject({
        id: "alert_existing",
        source: "saved_search",
      });
    });
  });
});
