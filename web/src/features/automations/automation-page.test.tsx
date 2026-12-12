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
import {
  afterEach,
  beforeEach,
  describe,
  expect,
  it,
  onTestFinished,
  vi,
} from "vitest";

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
import type {
  AutomationResponse,
  AutomationRoute,
} from "../../pages/automation-fetch-fake.ts";
import { AutomationPage } from "./automation-page";
import { stubFlowLayout } from "./flow/flow-test-dom";

const OTHER_ID = "aut_01920000-0000-7000-8000-000000000099";
const automationPath = `/v1/automations/${AUTOMATION_ID}`;
const deleteUrl = `${automationPath}?expected_revision=${AUTOMATION_REVISION}`;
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
  ...[
    `${automationPath}/history`,
    `/v1/automations/${OTHER_ID}/history`,
    "/v1/devices",
    "/v1/notification-destinations",
    "/v1/automations",
  ].map((path) => ({
    method: "GET",
    path,
    respond: () => ({ body: { items: [] } }),
  })),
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
        <Route path="/automations" element={<h1>Automations</h1>} />
        <Route path="/automations/:automationId" element={<AutomationPage />} />
      </Routes>
    </MemoryRouter>
  );

/** Check the log outside fetch: the page can catch a rejected request. */
const installPageFetch = (overrides: AutomationRoute[] = []) => {
  const allowed = routes(overrides);
  const requests = installAutomationFetch(allowed);
  onTestFinished(() => {
    expect(
      requests.filter(
        ({ method, path }) =>
          !allowed.some(
            (route) => route.method === method && route.path === path
          )
      )
    ).toStrictEqual([]);
  });
  return requests;
};

/** Hold the response until the test releases it, then join fetch itself. */
const deferredRoute = (method: string, path: string) => {
  const pending = Promise.withResolvers<AutomationResponse>();
  const route = { method, path, respond: () => pending.promise };
  return {
    route,
    sent: async (
      requests: ReturnType<typeof installPageFetch>,
      url = path,
      index = 0
    ) => {
      const exchange = await waitFor(() => {
        const matches = requests.filter(
          (request) => request.method === method && request.path === path
        );
        expect(matches.map((request) => request.url)).toStrictEqual(
          Array.from({ length: index + 1 }, () => url)
        );
        return matches[index];
      });
      return async (response: AutomationResponse) => {
        await act(async () => {
          pending.resolve(response);
          const delivered = await exchange.delivery;
          expect(delivered.status).toBe(response.status ?? 200);
        });
      };
    },
  };
};

const confirmRemoval = async () => {
  fireEvent.click(await screen.findByRole("button", { name: "More actions" }));
  fireEvent.click(await screen.findByRole("button", { name: "Remove…" }));
  fireEvent.click(screen.getByRole("button", { name: "Remove Automation" }));
};

const openAutomaticRuns = async () => {
  fireEvent.click(await screen.findByRole("button", { name: "More actions" }));
  return screen.findByRole("switch", { name: "Automatic Runs" });
};

const switchState = (control: HTMLElement) => ({
  checked: control.getAttribute("aria-checked"),
  disabled: control.hasAttribute("disabled"),
});

describe("Automation page", () => {
  beforeEach(stubFlowLayout);
  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it.each([
    [
      "started",
      {
        status: 202,
        body: runFixture({
          status: "running",
          data_evidence: "recorded",
          executions: [],
        }),
      },
    ],
    [
      "blocked by its Only if",
      {
        status: 409,
        body: {
          type: "about:blank",
          title: "Conflict",
          status: 409,
          detail: "automation conditions prevented manual admission",
          code: "conditions_false",
          history_id: SKIP_ID,
          history_url: `${automationPath}/history/${SKIP_ID}`,
        },
      },
    ],
  ])(
    "does not select on the page opened while a Run was %s",
    async (_, response) => {
      const post = deferredRoute("POST", runsPath);
      const requests = installPageFetch([post.route]);
      const errors = vi.spyOn(console, "error");
      renderPage();
      fireEvent.click(await screen.findByRole("button", { name: "Run now" }));
      const finish = await post.sent(requests);
      act(() => leave());
      await screen.findAllByRole("heading", { name: "Other" });

      await finish(response);
      expect(requestsFor(requests, "POST", runsPath)).toHaveLength(1);

      expect(screen.getByLabelText("Location").textContent).toBe(
        `/automations/${OTHER_ID}`
      );
      expect(errors).not.toHaveBeenCalled();
    }
  );

  it("does not leave the page opened while Remove was finishing", async () => {
    const removal = deferredRoute("DELETE", automationPath);
    const requests = installPageFetch([removal.route]);
    renderPage();
    await confirmRemoval();
    const finish = await removal.sent(requests, deleteUrl);
    act(() => leave());
    await screen.findAllByRole("heading", { name: "Other" });

    await finish({ status: 204 });

    expect(screen.getByLabelText("Location").textContent).toBe(
      `/automations/${OTHER_ID}`
    );
    expect(requestsFor(requests, "DELETE", automationPath)).toHaveLength(1);
  });

  it("returns to the list after a successful removal on the same page", async () => {
    const requests = installPageFetch([
      {
        method: "DELETE",
        path: automationPath,
        respond: () => ({ status: 204 }),
      },
    ]);
    renderPage();
    await confirmRemoval();
    await screen.findByRole("heading", { name: "Automations" });
    expect(screen.getByLabelText("Location").textContent).toBe("/automations");
    expect(
      requestsFor(requests, "DELETE", automationPath).map(({ url }) => url)
    ).toStrictEqual([deleteUrl]);
  });

  it("adopts the saved definition and revision without rereading", async () => {
    const saved = {
      ...automationFixture().definition,
      name: "Kitchen light from Core",
      enabled: false,
    };
    let revision = AUTOMATION_REVISION;
    const requests = installPageFetch([
      {
        method: "PUT",
        path: automationPath,
        respond: () => {
          revision += 1;
          return {
            body: automationFixture({
              revision,
              definition: {
                ...saved,
                enabled: revision === AUTOMATION_REVISION + 2,
              },
            }),
          };
        },
      },
    ]);
    renderPage();
    const automatic = await openAutomaticRuns();
    fireEvent.click(automatic);
    await screen.findByText("Off · runs only by hand");
    await waitFor(() =>
      expect(switchState(automatic)).toStrictEqual({
        checked: "false",
        disabled: false,
      })
    );
    await screen.findAllByRole("heading", { name: saved.name });

    fireEvent.click(automatic);
    await screen.findByText("On · runs by itself");
    await waitFor(() =>
      expect(switchState(automatic)).toStrictEqual({
        checked: "true",
        disabled: false,
      })
    );
    expect(requestsFor(requests, "GET", automationPath)).toHaveLength(1);
    const puts = requestsFor(requests, "PUT", automationPath);
    expect(puts.map(({ body }) => body)).toStrictEqual([
      {
        expected_revision: AUTOMATION_REVISION,
        definition: { ...automationFixture().definition, enabled: false },
      },
      {
        expected_revision: AUTOMATION_REVISION + 1,
        definition: { ...saved, enabled: true },
      },
    ]);
  });

  it("restores the last known switch when a conflict refresh fails", async () => {
    const refresh = deferredRoute("GET", automationPath);
    const requests = installPageFetch([
      {
        ...refresh.route,
        respond: vi
          .fn<AutomationRoute["respond"]>(refresh.route.respond)
          .mockReturnValueOnce({ body: automationFixture() }),
      },
      {
        method: "PUT",
        path: automationPath,
        respond: () =>
          problemResponse(
            409,
            "revision_conflict",
            "automation revision conflict"
          ),
      },
    ]);
    renderPage();
    const automatic = await openAutomaticRuns();
    fireEvent.click(automatic);
    const finish = await refresh.sent(requests, automationPath, 1);
    await screen.findByText(
      "It changed elsewhere, so nothing changed here. Showing the latest."
    );
    expect(switchState(automatic)).toStrictEqual({
      checked: "false",
      disabled: true,
    });

    await finish(problemResponse(503, "unavailable", "Core is busy"));

    expect(switchState(automatic)).toStrictEqual({
      checked: "true",
      disabled: false,
    });
    expect(screen.getByText("On · runs by itself")).toBeTruthy();
    expect(requestsFor(requests, "PUT", automationPath)).toHaveLength(1);
    expect(requestsFor(requests, "GET", automationPath)).toHaveLength(2);
  });
});
