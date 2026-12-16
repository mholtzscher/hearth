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
  createMemoryRouter,
  RouterProvider,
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
import { ConversationsProvider } from "../conversation/conversations-provider";
import { WorkspaceProvider } from "../workspace/workspace";
import { AutomationPage } from "./automation-page";
import { stubFlowLayout } from "./flow/flow-test-dom";

const OTHER_ID = "aut_01920000-0000-7000-8000-000000000099";
const automationPath = `/v1/automations/${AUTOMATION_ID}`;
const deleteUrl = `${automationPath}?expected_revision=${AUTOMATION_REVISION}`;
const runsPath = `${automationPath}/runs`;
const historyPath = `${automationPath}/history`;

const blockedStart = {
  status: 409,
  body: {
    type: "about:blank",
    title: "Conflict",
    status: 409,
    detail: "automation conditions prevented manual admission",
    code: "conditions_false",
    history_id: SKIP_ID,
    history_url: `${historyPath}/${SKIP_ID}`,
  },
};

const runDetail = (run: AutomationRun): AutomationRoute => ({
  method: "GET",
  path: `${historyPath}/${run.id}`,
  respond: () => ({ body: { kind: "run", run } }),
});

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
  ...[historyPath, `/v1/automations/${OTHER_ID}/history`].map((path) => ({
    method: "GET",
    path,
    respond: () => ({ body: { items: [], counts: emptyCounts } }),
  })),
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
  const remove = screen.getByRole("menuitem", { name: "Remove…" });
  // jsdom lacks the scrolling API the menu uses when focusing an item.
  Object.defineProperty(remove, "scrollIntoView", {
    value: vi.fn<HTMLElement["scrollIntoView"]>(),
  });
  fireEvent.click(remove);
  fireEvent.click(screen.getByRole("button", { name: "Remove Automation" }));
};

const automaticRuns = () =>
  screen.findByRole("switch", { name: "Automatic Runs" });

const switchState = (control: HTMLElement) => ({
  checked: control.getAttribute("aria-checked"),
  disabled: control.hasAttribute("disabled"),
});

const mount = (path: string) => {
  const router = createMemoryRouter(
    [
      {
        path: "/automations/:automationId",
        element: (
          <ConversationsProvider>
            <WorkspaceProvider>
              <AutomationPage />
            </WorkspaceProvider>
          </ConversationsProvider>
        ),
      },
    ],
    { initialEntries: [path] }
  );
  render(<RouterProvider router={router} />, {
    wrapper: HearthQueryProvider,
  });
  return router;
};
const expectConversation = async () => {
  const link = await screen.findByRole("link", {
    name: "Open conversation full-page",
  });
  expect(link.getAttribute("href")).toBe("/conversations/fresh");
};
describe("Automation page", () => {
  beforeEach(stubFlowLayout);
  afterEach(() => {
    cleanup();
    vi.useRealTimers();
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it("starts a separate chat on demand and sends the new draft with the selected Step", async () => {
    localStorage.clear();
    onTestFinished(() => localStorage.clear());
    const conversations = "/v1/agent/conversations";
    const requests = installPageFetch([
      {
        method: "GET",
        path: conversations,
        respond: () => ({
          body: {
            conversations: [
              {
                id: "fresh",
                created_at: "2026-02-01T09:00:00Z",
                preview: "Why wait?",
                message_count: 1,
                automation: { name: "New Automation" },
              },
              {
                id: "unrelated",
                created_at: "2026-02-01T09:00:00Z",
                preview: "Other",
                message_count: 1,
                automation: { name: "New Automation" },
              },
            ],
          },
        }),
      },
      {
        method: "GET",
        path: "/v1/agent/starter-questions",
        respond: () => ({
          body: { starter_questions: [], generated_at: null, enabled: false },
        }),
      },
      {
        method: "POST",
        path: "/v1/automations",
        respond: () => ({ body: automationFixture() }),
      },
      {
        method: "POST",
        path: conversations,
        respond: () => ({ body: { id: "fresh" } }),
      },
      {
        method: "GET",
        path: `${conversations}/fresh/messages`,
        respond: () => ({ body: { messages: [] } }),
      },
      {
        method: "POST",
        path: `${conversations}/fresh/messages/stream`,
        respond: () => ({ status: 503, body: { detail: "No provider" } }),
      },
    ]);
    const router = mount("/automations/new");
    await screen.findByRole("heading", { level: 1, name: "New Automation" });
    fireEvent.click(screen.getByRole("button", { name: "Ask Hearth" }));
    await screen.findByRole("textbox", { name: "Ask Hearth" });
    expect(requestsFor(requests, "POST", conversations)).toHaveLength(0);
    fireEvent.click(screen.getByRole("button", { name: "Close Hearth" }));
    await act(async () => {
      await vi.dynamicImportSettled();
    });
    const step = await waitFor(() => {
      const card = document.querySelector('[data-node-id="wait"]');
      if (!card) {
        throw new Error("No Wait yet");
      }
      return card;
    });
    fireEvent.click(step);
    fireEvent.click(screen.getByRole("button", { name: "Ask Hearth" }));
    const field = await screen.findByRole("textbox", {
      name: "Ask Hearth",
    });
    expect(
      createAgent()
        .snapshot()
        .map((entry) => entry.label)
    ).toContain("Ask Hearth");
    fireEvent.input(field, { target: { value: "Why wait?" } });
    fireEvent.click(screen.getByRole("button", { name: "Send message" }));
    await screen.findByRole("button", { name: "Retry message" });
    expect(requestsFor(requests, "POST", conversations)).toHaveLength(1);
    expect(
      requestsFor(
        requests,
        "POST",
        `${conversations}/fresh/messages/stream`
      ).map((request) => request.body)
    ).toStrictEqual([
      {
        text: "Why wait?",
        automation_context: {
          mode: "create",
          focus: ["step:wait"],
          definition_json: expect.stringContaining("New Automation"),
        },
      },
    ]);
    const beforeSave = router.state.location.pathname;
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await screen.findByRole("button", { name: "Edit" });
    expect([beforeSave, router.state.location.pathname]).toStrictEqual([
      "/automations/new",
      `/automations/${AUTOMATION_ID}`,
    ]);
    await expectConversation();
    cleanup();
    router.dispose();
    mount(`/automations/${AUTOMATION_ID}`);
    fireEvent.click(await screen.findByRole("button", { name: "Ask Hearth" }));
    await expectConversation();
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
    ["blocked by its Only if", blockedStart],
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
    const requests = installPageFetch([
      {
        method: "POST",
        path: runsPath,
        respond: () => ({ status: 202, body: run }),
      },
      runDetail(run),
    ]);
    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "Run now" }));
    await screen.findByText("Run started.");
    await screen.findByText(/Finished\. .* ran\./u);
    expect(screen.getByLabelText("Location").textContent).toBe(
      `/automations/${AUTOMATION_ID}?history_id=${run.id}`
    );
    expect(requestsFor(requests, "POST", runsPath)).toHaveLength(1);
    expect(requestsFor(requests, "GET", historyPath)).toHaveLength(2);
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
      installPageFetch([runDetail(run)]);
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
    const counts = { ...emptyCounts, all: 3, completed: 1, problems: 2 };
    installPageFetch([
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
      ...[selected, newer, older].map(runDetail),
    ]);
    renderPage(`?history_id=${selected.id}`);
    const drawn = /Finished\. .* ran\./u;
    await screen.findByText(drawn);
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
    screen.getByText(drawn);
    expect(screen.queryByRole("button", { name: /Ran.*Manual/u })).toBeNull();
    expect(screen.queryByRole("button", { name: "Show the plan" })).toBeNull();
    expect(
      ["Older Run", "Newer Run"].map((name) =>
        neighbor(name).hasAttribute("disabled")
      )
    ).toStrictEqual([true, true]);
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
    installPageFetch([
      { method: "POST", path: runsPath, respond: () => blockedStart },
      {
        method: "GET",
        path: `${historyPath}/${skip.id}`,
        respond: () => ({ body: { kind: "skip", skip } }),
      },
    ]);
    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "Run now" }));
    await screen.findByRole("button", { name: "Older Run" });
    expect(screen.getByLabelText("Location").textContent).toContain(
      `history_id=${skip.id}`
    );
  });

  it("retries a malformed earlier page without showing partial results", async () => {
    const latest = summary(runFixture());
    const older = { ...latest, id: "arn_older" };
    installPageFetch([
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
  });

  it("polls History without rereading a completed selection outside page one", async () => {
    vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
    const selected = runFixture();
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
      runDetail(selected),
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
    const automatic = await automaticRuns();
    expect(
      createAgent()
        .snapshot()
        .map((entry) => entry.label)
    ).toContain("Automatic Runs");
    fireEvent.click(automatic);
    await screen.findByText("Paused · Run now still works");
    await waitFor(() =>
      expect(switchState(automatic)).toStrictEqual({
        checked: "false",
        disabled: false,
      })
    );
    await screen.findAllByRole("heading", { name: saved.name });

    fireEvent.click(automatic);
    await screen.findByText("Runs automatically");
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
    const automatic = await automaticRuns();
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
    const automatic = await automaticRuns();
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
    await screen.findByText("Paused · Run now still works");
    expect(requestsFor(requests, "PUT", automationPath)).toHaveLength(2);
  });
});
