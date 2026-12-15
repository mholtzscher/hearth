import { setTimeout as delay } from "node:timers/promises";

import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { createAgent } from "@ui-sdk/react/agent";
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

import { HearthQueryProvider } from "../../api/query-provider";
import type { AutomationHistorySummary, AutomationRun } from "../../api/types";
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
  skipFixture,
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

const summary = (run: AutomationRun): AutomationHistorySummary => ({
  id: run.id,
  kind: "run",
  automation_id: run.automation_id,
  automation_name: run.automation_name,
  revision: run.revision,
  recorded_at: run.started_at,
  status: run.status,
  cause: run.cause,
  condition_mode: "not_configured",
  bypass_requested: false,
});

const neighbor = (name: string) => screen.getByRole("button", { name });

const emptyCounts = {
  all: 0,
  problems: 0,
  completed: 0,
  skipped: 0,
  running: 0,
};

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
  ...[`${automationPath}/history`, `/v1/automations/${OTHER_ID}/history`].map(
    (path) => ({
      method: "GET",
      path,
      respond: () => ({ body: { items: [], counts: emptyCounts } }),
    })
  ),
  ...["/v1/devices", "/v1/notification-destinations", "/v1/automations"].map(
    (path) => ({
      method: "GET",
      path,
      respond: () => ({ body: { items: [] } }),
    })
  ),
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
const renderPage = (search = "") =>
  render(
    <MemoryRouter initialEntries={[`/automations/${AUTOMATION_ID}${search}`]}>
      <Location />
      <Routes>
        <Route path="/automations" element={<h1>Automations</h1>} />
        <Route path="/automations/:automationId" element={<AutomationPage />} />
      </Routes>
    </MemoryRouter>,
    { wrapper: HearthQueryProvider }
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
    vi.useRealTimers();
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

  it("starts one Run, selects it and refreshes History", async () => {
    const run = runFixture();
    const entryPath = `${automationPath}/history/${run.id}`;
    const requests = installPageFetch([
      {
        method: "POST",
        path: runsPath,
        respond: () => ({ status: 202, body: run }),
      },
      {
        method: "GET",
        path: entryPath,
        respond: () => ({ body: { kind: "run", run } }),
      },
    ]);
    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "Run now" }));
    await screen.findByText("Run started.");
    await waitFor(() =>
      expect(requestsFor(requests, "GET", entryPath)).toHaveLength(1)
    );
    expect(screen.getByLabelText("Location").textContent).toBe(
      `/automations/${AUTOMATION_ID}?history_id=${run.id}`
    );
    expect(requestsFor(requests, "POST", runsPath)).toHaveLength(1);
    expect(
      requestsFor(requests, "GET", `${automationPath}/history`)
    ).toHaveLength(2);
    fireEvent.click(
      await screen.findByRole("button", { name: "Show the plan" })
    );
    expect(screen.getByLabelText("Location").textContent).toBe(
      `/automations/${AUTOMATION_ID}`
    );
  });

  it.each(["History", "Close History"])(
    "returns to the plan when closing with %s, preserving other URL parameters",
    async (name) => {
      const run = runFixture();
      installPageFetch([
        {
          method: "GET",
          path: `${automationPath}/history/${run.id}`,
          respond: () => ({ body: { kind: "run", run } }),
        },
      ]);
      renderPage(`?source=link&history_id=${run.id}`);
      await screen.findByRole("button", { name: "Older Run" });
      expect(
        screen.queryByRole("button", { name: "Show the plan" })
      ).toBeNull();
      fireEvent.click(screen.getByRole("button", { name }));
      expect(screen.getByLabelText("Location").textContent).toBe(
        `/automations/${AUTOMATION_ID}?source=link`
      );
      expect(screen.queryByRole("region", { name: "History" })).toBeNull();
      expect(screen.queryByRole("button", { name: "Older Run" })).toBeNull();
    }
  );

  it("keeps a deep-linked Run drawn outside filtered matches and navigates loaded matches", async () => {
    const selected = runFixture();
    const newer = runFixture({ id: "arn_new", status: "failed" });
    const older = runFixture({ id: "arn_old", status: "failed" });
    const historyPath = `${automationPath}/history`;
    const counts = { ...emptyCounts, all: 3, completed: 1, problems: 2 };
    const requests = installPageFetch([
      {
        method: "GET",
        path: historyPath,
        respond: ({ url }) => ({
          body: {
            counts,
            items: url.includes("filter=problems")
              ? [summary(newer), summary(older)]
              : [summary(selected), summary(newer), summary(older)],
          },
        }),
      },
      ...[selected, newer, older].map((run) => ({
        method: "GET",
        path: `${historyPath}/${run.id}`,
        respond: () => ({ body: { kind: "run", run } }),
      })),
    ]);
    renderPage(`?history_id=${selected.id}`);
    await screen.findByRole("button", { name: "Older Run" });
    const trigger = await screen.findByRole("button", {
      name: "Filter history, 2 problems",
    });
    // jsdom lacks the scrolling API used when the menu focuses an item.
    Object.defineProperty(HTMLElement.prototype, "scrollIntoView", {
      configurable: true,
      value: vi.fn<() => void>(),
    });
    onTestFinished(() => {
      Reflect.deleteProperty(HTMLElement.prototype, "scrollIntoView");
    });
    const agent = createAgent();
    expect(agent.snapshot()).toContainEqual(
      expect.objectContaining({
        component: "menu",
        label: "Filter history, 2 problems",
      })
    );
    fireEvent.click(trigger);
    fireEvent.click(await screen.findByRole("menuitem", { name: /Problems/u }));
    const matches = await screen.findAllByRole("button", {
      name: /Failed.*Manual/u,
      pressed: false,
    });
    expect(screen.queryByRole("button", { name: "Show the plan" })).toBeNull();
    expect(
      ["Older Run", "Newer Run"].map((name) =>
        neighbor(name).hasAttribute("disabled")
      )
    ).toStrictEqual([true, true]);
    expect(
      requestsFor(requests, "GET", `${historyPath}/${selected.id}`)
    ).toHaveLength(1);
    fireEvent.click(matches[0]);
    await waitFor(() =>
      expect(neighbor("Older Run").hasAttribute("disabled")).toBeFalsy()
    );
    fireEvent.click(neighbor("Older Run"));
    await waitFor(() =>
      expect(matches[1].getAttribute("aria-pressed")).toBe("true")
    );
    await waitFor(() =>
      expect(neighbor("Newer Run").hasAttribute("disabled")).toBeFalsy()
    );
    fireEvent.click(neighbor("Newer Run"));
    await waitFor(() =>
      expect(matches[0].getAttribute("aria-pressed")).toBe("true")
    );
    fireEvent.click(matches[0]);
    expect(screen.getByLabelText("Location").textContent).toBe(
      `/automations/${AUTOMATION_ID}`
    );
  });

  it("selects the recorded Skip when a manual start is blocked", async () => {
    const skip = skipFixture({ reason: "conditions_false" });
    const requests = installPageFetch([
      {
        method: "POST",
        path: runsPath,
        respond: () => ({
          status: 409,
          body: {
            type: "about:blank",
            title: "Conflict",
            status: 409,
            code: "conditions_false",
            detail: "automation conditions prevented manual admission",
            history_id: skip.id,
            history_url: `${automationPath}/history/${skip.id}`,
          },
        }),
      },
      {
        method: "GET",
        path: `${automationPath}/history/${skip.id}`,
        respond: () => ({ body: { kind: "skip", skip } }),
      },
    ]);
    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "Run now" }));
    await waitFor(() =>
      expect(screen.getByLabelText("Location").textContent).toContain(
        `history_id=${skip.id}`
      )
    );
    await waitFor(() =>
      expect(
        requestsFor(requests, "GET", `${automationPath}/history/${skip.id}`)
      ).toHaveLength(1)
    );
  });

  it("retries a malformed earlier page without showing partial results", async () => {
    const historyPath = `${automationPath}/history`;
    const latest = summary(runFixture());
    const older = { ...latest, id: "arn_older" };
    const requests = installPageFetch([
      {
        method: "GET",
        path: historyPath,
        respond: vi
          .fn<AutomationRoute["respond"]>(() => ({ body: { items: [older] } }))
          .mockReturnValueOnce({
            body: {
              items: [latest],
              counts: { ...emptyCounts, all: 2, completed: 2 },
              next_cursor: "opaque/+",
            },
          })
          .mockReturnValueOnce({
            body: { items: [older], next_cursor: 42 },
          }),
      },
    ]);
    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "History" }));
    const more = { name: "Show earlier runs" };
    const ran = { name: /Ran.*Manual/u };
    fireEvent.click(await screen.findByRole("button", more));
    await screen.findByText("Couldn't load earlier runs.");
    expect(screen.getAllByRole("button", ran)).toHaveLength(1);

    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    await waitFor(() =>
      expect(screen.getAllByRole("button", ran)).toHaveLength(2)
    );
    expect(screen.queryByRole("button", more)).toBeNull();
    expect(screen.queryByText("Couldn't load earlier runs.")).toBeNull();
    const first = `${historyPath}?limit=50&filter=all`;
    const earlier = `${historyPath}?limit=50&cursor=opaque%2F%2B&filter=all`;
    expect(
      requestsFor(requests, "GET", historyPath).map(({ url }) => url)
    ).toStrictEqual([first, earlier, earlier]);
  });

  it("polls History without rereading a completed selection outside page one", async () => {
    vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
    const selected = runFixture();
    const historyPath = `${automationPath}/history`;
    const entryPath = `${historyPath}/${selected.id}`;
    const active = runFixture({ id: "arn_active", status: "running" });
    const requests = installPageFetch([
      {
        method: "GET",
        path: historyPath,
        respond: () => ({
          body: {
            items: [summary(active)],
            counts: { ...emptyCounts, all: 2, completed: 1, running: 1 },
            next_cursor: "older",
          },
        }),
      },
      {
        method: "GET",
        path: entryPath,
        respond: () => ({ body: { kind: "run", run: selected } }),
      },
    ]);
    renderPage(`?history_id=${selected.id}`);
    await screen.findByRole("button", { name: /Running.*Manual/u });
    await screen.findByRole("button", { name: "Older Run" });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(5000);
    });
    await waitFor(() =>
      expect(requestsFor(requests, "GET", historyPath)).toHaveLength(2)
    );
    expect(requestsFor(requests, "GET", entryPath)).toHaveLength(1);
  });

  it("stops polling History and the selected Run on success", async () => {
    // Control the polling clock while the fetch fake delivers on real timers.
    vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
    let run = runFixture({ status: "running", executions: [] });
    const older = { ...summary(runFixture()), id: "arn_older" };
    const historyPath = `${automationPath}/history`;
    const entryPath = `${historyPath}/${run.id}`;
    const requests = installPageFetch([
      {
        method: "GET",
        path: historyPath,
        respond: () => ({
          body: {
            items: [summary(run), older],
            counts: {
              ...emptyCounts,
              all: 2,
              completed: run.status === "running" ? 1 : 2,
              running: run.status === "running" ? 1 : 0,
            },
          },
        }),
      },
      {
        method: "GET",
        path: entryPath,
        respond: () => ({ body: { kind: "run", run } }),
      },
    ]);
    const reads = () => ({
      history: requestsFor(requests, "GET", historyPath).length,
      entry: requestsFor(requests, "GET", entryPath).length,
    });
    renderPage(`?history_id=${run.id}`);
    await screen.findByRole("button", { name: /Running.*Manual/u });
    await screen.findByText(/Running.*so far\./u);
    expect(reads()).toStrictEqual({ history: 1, entry: 1 });

    run = runFixture({ status: "succeeded" });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(5000);
    });
    await waitFor(() =>
      expect(
        screen.getAllByRole("button", { name: /Ran.*Manual/u })
      ).toHaveLength(2)
    );
    await screen.findByText(/Finished\. .* ran\./u);
    expect(reads()).toStrictEqual({ history: 2, entry: 2 });

    await act(async () => {
      await vi.advanceTimersByTimeAsync(15_000);
    });
    expect(reads()).toStrictEqual({ history: 2, entry: 2 });
  });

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

  it("checks an unconfirmed change without replaying it on reconnect", async () => {
    const requests = installPageFetch([
      {
        method: "PUT",
        path: automationPath,
        respond: () => {
          throw new TypeError("Connection lost");
        },
      },
    ]);
    renderPage();
    const automatic = await openAutomaticRuns();
    fireEvent(window, new Event("offline"));
    fireEvent.click(automatic);
    await screen.findByText("Hearth couldn't confirm the change.");
    await waitFor(() =>
      expect(switchState(automatic)).toStrictEqual({
        checked: "true",
        disabled: false,
      })
    );
    await act(async () => {
      fireEvent(window, new Event("online"));
      await delay(0);
    });
    expect(requestsFor(requests, "PUT", automationPath)).toHaveLength(1);
    expect(requestsFor(requests, "GET", automationPath)).toHaveLength(2);
  });

  it("keeps the last known switch on refresh failure and ignores a retry older than a save", async () => {
    const retry = deferredRoute("GET", automationPath);
    const saved = automationFixture({
      revision: AUTOMATION_REVISION + 1,
      definition: { ...automationFixture().definition, enabled: false },
    });
    const refresh = deferredRoute("GET", automationPath);
    const requests = installPageFetch([
      {
        ...refresh.route,
        respond: vi
          .fn<AutomationRoute["respond"]>(retry.route.respond)
          .mockReturnValueOnce({ body: automationFixture() })
          .mockImplementationOnce(refresh.route.respond),
      },
      {
        method: "PUT",
        path: automationPath,
        respond: vi
          .fn<AutomationRoute["respond"]>(() => ({ body: saved }))
          .mockReturnValueOnce(
            problemResponse(
              409,
              "revision_conflict",
              "automation revision conflict"
            )
          ),
      },
    ]);
    renderPage();
    const automatic = await openAutomaticRuns();
    fireEvent.click(automatic);
    const finish = await refresh.sent(requests, automationPath, 1);
    await screen.findByText("It changed elsewhere, so nothing changed here.");
    expect(switchState(automatic)).toStrictEqual({
      checked: "false",
      disabled: true,
    });

    await finish(problemResponse(503, "unavailable", "Core is busy"));

    const warning =
      "Couldn't refresh this Automation. Showing the last known version.";
    await screen.findByText(warning);
    expect(switchState(automatic)).toStrictEqual({
      checked: "true",
      disabled: false,
    });

    fireEvent.click(screen.getByText("Try again"));
    const finishRetry = await retry.sent(requests, automationPath, 2);
    expect(screen.queryByText(warning)).toBeNull();
    fireEvent.click(automatic);
    await waitFor(() =>
      expect(switchState(automatic)).toStrictEqual({
        checked: "false",
        disabled: false,
      })
    );
    await finishRetry({ body: automationFixture() });
    await screen.findByText("Off · runs only by hand");
    expect(requestsFor(requests, "PUT", automationPath)).toHaveLength(2);
  });
});
