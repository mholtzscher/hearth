import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import type { AutomationArtifact } from "../../api/agent";
import { HearthQueryProvider } from "../../api/query-provider";
import { AutomationArtifactPreview } from "./automation-artifact-preview";

describe("Automation artifact preview", () => {
  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
  });

  it("keeps a replacement reviewable when its saved baseline is missing", async () => {
    const fetchSaved = vi
      .fn<typeof fetch>()
      .mockResolvedValue(new Response(null, { status: 404 }));
    vi.stubGlobal("fetch", fetchSaved);
    render(
      <AutomationArtifactPreview
        active
        open={false}
        onSelect={vi.fn<() => void>()}
        artifact={{
          kind: "hearth.automation",
          artifact_id: "replacement",
          schema_version: 1,
          mode: "replace",
          automation_id: "aut_01920000-0000-7000-8000-000000000001",
          expected_revision: 7,
          definition_json:
            '{"name":"Bedtime","enabled":false,"triggers":[],"steps":[{"id":"wait","kind":"delay","duration_ms":1000}]}',
        }}
      />,
      { wrapper: HearthQueryProvider }
    );
    await expect(
      screen.findByText("Bedtime", { selector: "h3" })
    ).resolves.toBeTruthy();
    expect(screen.getByText("Unsaved draft")).toBeTruthy();
    expect(screen.getByText("Changes to revision 7 · not saved")).toBeTruthy();
    expect(
      screen.getByRole("button", { name: "Review and save" })
    ).toBeTruthy();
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
        open={false}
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
