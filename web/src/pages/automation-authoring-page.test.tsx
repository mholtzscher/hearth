import {
  within,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { HearthQueryProvider } from "../api/query-provider";
import { AutomationPage } from "../features/automations/automation-page";
import {
  setAutomationName,
  stubFlowLayout,
} from "../features/automations/flow/flow-test-dom";
import { WorkspaceProvider } from "../features/workspace/workspace";

const id = "aut_019a5b00-0000-7000-8000-000000000001";
const definition = {
  name: "Function Automation",
  enabled: false,
  triggers: [],
  steps: [
    {
      id: "refresh",
      kind: "function",
      adapter_id: "sim-healthy",
      function_key: "inspect",
      contract_fingerprint: `sha256-v1:${"a".repeat(64)}`,
      arguments: {},
    },
  ],
};
const saved = {
  id,
  revision: 1,
  definition,
  created_at: "now",
  updated_at: "now",
};
const json = (body: unknown, status = 200) => Response.json(body, { status });
const respond = (body: unknown, status = 200) =>
  Promise.resolve(json(body, status));

const mount = () => {
  render(
    <RouterProvider
      router={createMemoryRouter(
        [
          {
            path: "/automations/:automationId",
            element: (
              <WorkspaceProvider>
                <AutomationPage />
              </WorkspaceProvider>
            ),
          },
        ],
        { initialEntries: [`/automations/${id}`] }
      )}
    />,
    { wrapper: HearthQueryProvider }
  );
};
const openEditor = async () => {
  fireEvent.click(await screen.findByRole("button", { name: "Edit" }));
  await screen.findByRole("button", { name: "Save" });
};

describe("automation authoring", () => {
  beforeEach(stubFlowLayout);
  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
  });

  it("keeps the draft editor and Save-as-new recovery after the saved definition is deleted", async () => {
    vi.stubGlobal("fetch", (url: string, init?: RequestInit) => {
      if (url !== `/v1/automations/${id}`) {
        return respond({ items: [] });
      }
      if (init?.method === "PUT") {
        return respond(
          {
            title: "Not Found",
            code: "not_found",
            detail: "automation resource not found",
          },
          404
        );
      }
      return respond(saved);
    });
    mount();
    await openEditor();
    await setAutomationName("My retained draft");
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    fireEvent.click(
      within(screen.getByRole("alertdialog")).getByRole("button", {
        name: "Save",
      })
    );
    await screen.findByRole("button", { name: "Save as new" });
    expect(screen.getByLabelText("Name")).toHaveProperty(
      "value",
      "My retained draft"
    );
    expect(screen.getByRole("button", { name: "Save as new" })).toHaveProperty(
      "disabled",
      false
    );
  });

  it("shows an actionable Step diagnostic for a rejected Function reference", async () => {
    vi.stubGlobal("fetch", (url: string, init?: RequestInit) => {
      if (url !== `/v1/automations/${id}`) {
        return respond({ items: [] });
      }
      if (init?.method === "PUT") {
        return respond(
          {
            title: "Unprocessable Entity",
            detail: "invalid automation Function reference",
            diagnostics: [
              {
                code: "function_contract_changed",
                path: "/definition/steps/0",
                step_id: "refresh",
              },
            ],
            errors: [
              {
                location: "body.definition.steps[0]",
                message: "step refresh: function_contract_changed",
              },
            ],
          },
          422
        );
      }
      return respond(saved);
    });
    mount();
    await openEditor();
    await setAutomationName("Changed");
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    fireEvent.click(
      within(screen.getByRole("alertdialog")).getByRole("button", {
        name: "Save",
      })
    );
    await waitFor(() =>
      expect(document.body.textContent).toContain("function_contract_changed")
    );
    expect(
      screen.getByRole("button", { name: "Show Step refresh" })
    ).toHaveProperty("disabled", false);
    fireEvent.click(screen.getByRole("button", { name: "Show Step refresh" }));
    await waitFor(() =>
      expect(
        // Focus lands on the Step's card on the flow.
        document.activeElement?.querySelector<HTMLElement>(
          "[data-automation-step-id]"
        )?.dataset.automationStepId
      ).toBe("refresh")
    );
    expect(screen.getByLabelText("Name")).toHaveProperty("value", "Changed");
  });
});
