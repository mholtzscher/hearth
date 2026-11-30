import { setTimeout as delay } from "node:timers/promises";

import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { useEffect } from "react";
import {
  MemoryRouter,
  Route,
  Routes,
  useLocation,
  useNavigate,
} from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  AUTOMATION_ID,
  AUTOMATION_REVISION,
  automationFixture,
  entityFixture,
  installAutomationFetch,
  problemResponse,
  requestsFor,
  runFixture,
  SKIP_ID,
} from "../../pages/automation-fetch-fake.ts";
import type { AutomationRoute } from "../../pages/automation-fetch-fake.ts";
import { AutomationPage } from "./automation-page";
import { stubFlowLayout } from "./flow/flow-test-dom";

const OTHER_ID = "aut_01920000-0000-7000-8000-000000000099";
const automationPath = `/v1/automations/${AUTOMATION_ID}`;
const runsPath = `${automationPath}/runs`;

const routes = (overrides: AutomationRoute[] = []): AutomationRoute[] => [
  ...overrides,
  {
    method: "GET",
    path: automationPath,
    respond: () => ({ body: automationFixture() }),
  },
  {
    method: "GET",
    path: `/v1/automations/${OTHER_ID}`,
    respond: () => ({
      body: automationFixture({
        id: OTHER_ID,
        definition: { ...automationFixture().definition, name: "Other" },
      }),
    }),
  },
  {
    method: "GET",
    path: /^\/v1\/automations\/[^/]+\/history$/u,
    respond: () => ({ body: { items: [] } }),
  },
  {
    method: "GET",
    path: "/v1/entities",
    respond: () => ({ body: { items: [entityFixture()] } }),
  },
];

/** The page in one router, with the location shown; `leave` opens another Automation as Back or a link would. */
let leave = () => {};
const Location = () => {
  const location = useLocation();
  const navigate = useNavigate();
  useEffect(() => {
    leave = () => {
      void navigate(`/automations/${OTHER_ID}`);
    };
  }, [navigate]);
  return (
    <output aria-label="Location">{location.pathname + location.search}</output>
  );
};
const renderPage = () =>
  render(
    <MemoryRouter initialEntries={[`/automations/${AUTOMATION_ID}`]}>
      <Location />
      <Routes>
        <Route path="/automations/:automationId" element={<AutomationPage />} />
      </Routes>
    </MemoryRouter>
  );

/** Holds every `method` request until released, after the fake is installed. */
const holdRequests = (method: string) => {
  const served = globalThis.fetch;
  const sent = Promise.withResolvers<undefined>();
  const release = Promise.withResolvers<undefined>();
  vi.stubGlobal(
    "fetch",
    async (input: RequestInfo | URL, init?: RequestInit) => {
      if (init?.method === method) {
        sent.resolve(undefined);
        await release.promise;
      }
      return served(input, init);
    }
  );
  return { sent: sent.promise, release: () => release.resolve(undefined) };
};
const settle = () => delay(50);

describe("Automation page", () => {
  beforeEach(stubFlowLayout);
  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it.each([
    ["started", { status: 201, body: runFixture() }],
    [
      "blocked by its Only if",
      {
        status: 409,
        body: {
          type: "about:blank",
          title: "409",
          status: 409,
          detail: "Only if said no",
          code: "conditions_false",
          history_id: SKIP_ID,
        },
      },
    ],
  ])(
    "does not select on the page opened while a Run was %s",
    async (_, response) => {
      installAutomationFetch(
        routes([{ method: "POST", path: runsPath, respond: () => response }])
      );
      const { sent: posted, release } = holdRequests("POST");
      const errors = vi.spyOn(console, "error");
      renderPage();
      fireEvent.click(await screen.findByRole("button", { name: "Run now" }));
      await posted;
      act(() => leave());
      await screen.findAllByRole("heading", { name: "Other" });

      release();
      await settle();

      expect(screen.getByLabelText("Location").textContent).toBe(
        `/automations/${OTHER_ID}`
      );
      expect(errors).not.toHaveBeenCalled();
    }
  );

  it("does not leave the page opened while Remove was finishing", async () => {
    installAutomationFetch(
      routes([
        {
          method: "DELETE",
          path: automationPath,
          respond: () => ({ body: {} }),
        },
      ])
    );
    const { sent, release } = holdRequests("DELETE");
    renderPage();
    fireEvent.click(
      await screen.findByRole("button", { name: "More actions" })
    );
    fireEvent.click(await screen.findByRole("button", { name: "Remove…" }));
    fireEvent.click(screen.getByRole("button", { name: "Remove Automation" }));
    await sent;
    act(() => leave());
    await screen.findAllByRole("heading", { name: "Other" });

    release();
    await settle();

    expect(screen.getByLabelText("Location").textContent).toBe(
      `/automations/${OTHER_ID}`
    );
  });

  it("shows the saved state when the reread after turning it off fails", async () => {
    let reads = 0;
    const requests = installAutomationFetch(
      routes([
        {
          method: "GET",
          path: automationPath,
          respond: () => {
            reads += 1;
            return reads === 1
              ? { body: automationFixture() }
              : problemResponse(503, "unavailable", "Core is busy");
          },
        },
        {
          method: "PUT",
          path: automationPath,
          respond: ({ body }) => ({
            body: automationFixture({
              revision: AUTOMATION_REVISION + 1,
              definition: (body as { definition: never }).definition,
            }),
          }),
        },
      ])
    );
    renderPage();
    fireEvent.click(
      await screen.findByRole("button", { name: "More actions" })
    );
    const automatic = await screen.findByRole("switch", {
      name: "Automatic Runs",
    });
    fireEvent.click(automatic);
    await waitFor(() => expect(automatic.hasAttribute("disabled")).toBeFalsy());
    expect(screen.getByText("Off · runs only by hand")).toBeTruthy();
    expect(automatic.getAttribute("aria-checked")).toBe("false");

    fireEvent.click(automatic);
    await screen.findByText("On · runs by itself");
    const puts = requestsFor(requests, "PUT", automationPath);
    expect(puts).toHaveLength(2);
    expect(puts[1]?.body).toMatchObject({
      expected_revision: AUTOMATION_REVISION + 1,
    });
  });
});
