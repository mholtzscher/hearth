import {
  cleanup,
  fireEvent,
  render,
  screen,
  within,
} from "@testing-library/react";
import { createMemoryRouter, Outlet, RouterProvider } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";

import { pairedEntityResponse } from "../../../.storybook/paired-fixtures";
import { HearthQueryProvider } from "../../api/query-provider";
import { stubSheetLayout } from "../../components/sheet-test-layout";
import { ViewDataProvider } from "../views/data/provider";
import { WorkspaceProvider } from "../workspace/workspace";
import { Canvas } from "./canvas";

const id = "ent_019a3e6a-4111-7000-8000-000000000001";
const entity = {
  id,
  type: "hearth.temperature/v1",
  name: "Temperature",
  enabled: true,
  availability: { status: "available" },
  support: {},
  quantities: { "": { unit: "Cel", label: "°C", fraction_digits: 1 } },
  state: { value: 21.5, observed_at: "2026-11-05T22:00:00Z" },
};
const definition = {
  schema_version: 1,
  catalog_version: "hearth.dashboard/v1",
  title: "Climate",
  spec: {
    root: "metric",
    elements: {
      metric: {
        type: "Metric",
        props: {
          label: "Living room",
          source: {
            kind: "entity-state",
            entity_id: id,
            entity_type: entity.type,
          },
        },
      },
    },
  },
};
const navigationCases = [
  { state: "invalid", phone: false },
  { state: "unsaved", phone: false },
  { state: "invalid", phone: true },
  { state: "unsaved", phone: true },
] as const;

const respond = (value: unknown) => Promise.resolve(Response.json(value));

const Root = () => (
  <ViewDataProvider>
    <WorkspaceProvider>
      <Outlet />
    </WorkspaceProvider>
  </ViewDataProvider>
);

const mount = () => {
  vi.spyOn(globalThis, "fetch").mockImplementation((input) => {
    const path = String(input);
    if (path === "/v1/dashboards/dash-1") {
      return respond({
        id: "dash-1",
        revision: 1,
        definition,
        created_at: "",
        updated_at: "",
      });
    }
    if (path === `/v1/entities/${id}`) {
      return respond(
        pairedEntityResponse(entity, {
          ...entity,
          quantities: {
            "": { unit: "mCel", label: "mCel", fraction_digits: 0 },
          },
          state: { ...entity.state, value: 21_500 },
        })
      );
    }
    if (path.startsWith("/v1/entities?")) {
      return respond({ items: [entity] });
    }
    throw new Error(`Unexpected request ${path}`);
  });
  const router = createMemoryRouter(
    [
      {
        path: "/",
        element: <Root />,
        children: [
          { path: "dashboards/:id", element: <Canvas dashboardPage /> },
          { path: "entities/:entityId", element: <p>Entity detail route</p> },
        ],
      },
    ],
    { initialEntries: ["/dashboards/dash-1"] }
  );
  render(<RouterProvider router={router} />, {
    wrapper: HearthQueryProvider,
  });
  return router;
};

const followSource = async (card: HTMLElement, phone: boolean) => {
  fireEvent.click(within(card).getByRole("button", { name: "Source" }));
  const panel = await screen.findByRole("dialog", { name: "Reading details" });
  expect(panel.dataset.presentation).toBe(phone ? "sheet" : "popover");
  fireEvent.click(within(panel).getByRole("link", { name: "Temperature" }));
  return screen.findByRole("alertdialog", { name: "Keep your changes?" });
};

/** Drive the guarded draft up to the Source-navigation decision dialog. */
const openGuardedSourceNavigation = async ({
  state,
  phone,
}: {
  state: "invalid" | "unsaved";
  phone: boolean;
}) => {
  if (phone) {
    stubSheetLayout();
  }
  vi.stubGlobal("matchMedia", (query: string) => ({
    matches: phone && query === "(max-width: 720px)",
    addEventListener() {},
    removeEventListener() {},
  }));
  const router = mount();
  const card = await screen.findByRole("article", { name: "Living room" });
  await within(card).findByText("21.5");
  fireEvent.click(screen.getByRole("button", { name: "Edit" }));
  const text = state === "invalid" ? "" : "Edited climate";
  fireEvent.input(screen.getByLabelText("Dashboard title"), {
    target: { value: text },
  });
  const dialog = await followSource(card, phone);
  return { router, card, dialog, text };
};

describe("dashboard source navigation", () => {
  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it.each(navigationCases)(
    "guards Source navigation with $state input (phone=$phone)",
    async ({ state, phone }) => {
      const { router, dialog } = await openGuardedSourceNavigation({
        state,
        phone,
      });
      expect(
        screen.queryByRole("dialog", { name: "Reading details" })
      ).toBeNull();
      expect(router.state.location.pathname).toBe("/dashboards/dash-1");
      expect(
        within(dialog).getByRole("button", { name: "Save" })
      ).toHaveProperty("disabled", state === "invalid");
    }
  );

  it.each(navigationCases)(
    "keeps a $state draft when staying and reveals the entity route after discarding (phone=$phone)",
    async ({ state, phone }) => {
      const { router, card, dialog, text } = await openGuardedSourceNavigation({
        state,
        phone,
      });
      fireEvent.click(within(dialog).getByRole("button", { name: "Stay" }));
      expect(screen.getByLabelText("Dashboard title")).toHaveProperty(
        "value",
        text
      );
      const reopened = await followSource(card, phone);
      fireEvent.click(
        within(reopened).getByRole("button", {
          name: "Discard",
        })
      );
      await expect(
        screen.findByText("Entity detail route")
      ).resolves.toBeTruthy();
      expect(router.state.location.pathname).toBe(`/entities/${id}`);
    }
  );
});
