import { QueryClientProvider } from "@tanstack/react-query";
import {
  fireEvent,
  renderHook,
  cleanup,
  render,
  screen,
} from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import type { AutomationChanges, AutomationArtifact } from "../../api/agent";
import { parseAutomationResponse } from "../../api/automation-json";
import { useBaseUrlVersion } from "../../api/client";
import { createHearthQueryClient } from "../../api/query-client";
import { HearthQueryProvider } from "../../api/query-provider";
import type { Automation } from "../../api/types";
import { reconcileAutomation } from "../automations/automation-queries";
import { AutomationArtifactPreview } from "./automation-artifact-preview";

const replacement = {
  kind: "hearth.automation",
  artifact_id: "replacement",
  schema_version: 1,
  mode: "replace",
  automation_id: "aut_01920000-0000-7000-8000-000000000001",
  expected_revision: 7,
  definition_json:
    '{"name":"Bedtime","enabled":false,"triggers":[],"steps":[{"id":"wait","kind":"delay","duration_ms":1000}]}',
} satisfies AutomationArtifact;
const suggestion = {
  kind: "hearth.automation_changes",
  artifact_id: "suggestion",
  schema_version: 1,
  base: {
    mode: "replace",
    automation_id: replacement.automation_id,
    expected_revision: 7,
    definition_sha256: "a".repeat(64),
  },
  summary: "Rename the Automation",
  changes: [
    { op: "set", target: "automation", pointer: "/name", value: "Bedtime" },
  ],
  definition_json: replacement.definition_json,
} satisfies AutomationChanges;

const saved = (revision: number, name: string) =>
  parseAutomationResponse<Automation>(
    JSON.stringify({
      id: replacement.automation_id,
      revision,
      created_at: "2026-11-09T09:00:00Z",
      updated_at: "2026-11-09T09:30:00Z",
      definition: { ...JSON.parse(replacement.definition_json), name },
    })
  );

describe("Automation artifact preview", () => {
  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
  });

  it.each([replacement, suggestion])(
    "updates $kind in place after saving an edited draft",
    async (artifact) => {
      vi.stubGlobal(
        "fetch",
        vi
          .fn<typeof fetch>()
          .mockResolvedValue(Response.json(saved(7, "Evening")))
      );
      const client = createHearthQueryClient();
      const onSelect = vi.fn<() => void>();
      const version = renderHook(useBaseUrlVersion).result.current;
      render(
        <QueryClientProvider client={client}>
          <AutomationArtifactPreview
            active
            open
            onSelect={onSelect}
            artifact={artifact}
          />
        </QueryClientProvider>
      );
      await expect(
        screen.findByText("Changes to revision 7 · not saved")
      ).resolves.toBeTruthy();
      expect(screen.getByText("Unsaved draft")).toBeTruthy();

      await reconcileAutomation(client, version, saved(8, "Late evening"));
      await expect(
        screen.findByText("Saved as revision 8")
      ).resolves.toBeTruthy();
      expect(screen.queryByText("Unsaved draft")).toBeNull();
      fireEvent.click(screen.getByRole("button", { name: "Open" }));
      expect(onSelect).toHaveBeenCalledWith(
        expect.objectContaining({
          mode: "reference",
          automation_id: replacement.automation_id,
        })
      );
    }
  );

  it("keeps the proposal visible when the Automation was deleted", async () => {
    vi.stubGlobal(
      "fetch",
      vi
        .fn<typeof fetch>()
        .mockResolvedValue(new Response(null, { status: 404 }))
    );
    render(
      <AutomationArtifactPreview
        active
        open
        onSelect={vi.fn<() => void>()}
        artifact={replacement}
      />,
      { wrapper: HearthQueryProvider }
    );
    await expect(screen.findByText("No longer saved")).resolves.toBeTruthy();
    expect(screen.getByText("Bedtime", { selector: "h3" })).toBeTruthy();
    expect(screen.queryByText("Unsaved draft")).toBeNull();
    expect(screen.getByRole("button", { name: "Open" })).toBeTruthy();
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("shows an inline error when a saved reference has an invalid definition", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn<typeof fetch>().mockResolvedValue(
        Response.json(
          {
            automation_id: "aut_01920000-0000-7000-8000-000000000001",
            revision: 1,
            definition: {
              name: "Invalid saved definition",
              enabled: true,
              triggers: [],
              steps: [],
            },
          },
          { status: 200 }
        )
      )
    );
    const artifact: AutomationArtifact = {
      kind: "hearth.automation",
      artifact_id: "reference",
      schema_version: 1,
      mode: "reference",
      automation_id: "aut_01920000-0000-7000-8000-000000000001",
    };
    render(
      <AutomationArtifactPreview
        artifact={artifact}
        active
        open
        onSelect={vi.fn<() => void>()}
      />,
      { wrapper: HearthQueryProvider }
    );
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toBe(
      "Could not load this Automation. Open it in Automations to try again."
    );
    expect(screen.queryByText("Loading Automation…")).toBeNull();
    expect(screen.queryByText("Unsaved draft")).toBeNull();
    expect(screen.getByRole("button", { name: "Open" })).toBeTruthy();
  });
});
