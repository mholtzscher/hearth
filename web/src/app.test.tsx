import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { StrictMode } from "react";
import { createHashRouter, Outlet, useLocation } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import App, { appRoutes } from "./app";

let router: ReturnType<typeof createHashRouter> | undefined;

const renderApp = (strict = false) => {
  router = createHashRouter(appRoutes);
  const app = <App router={router} />;
  return render(strict ? <StrictMode>{app}</StrictMode> : app);
};

const TestShell = () => {
  if (useLocation().pathname === "/broken-shell") {
    throw new Error("private diagnostic");
  }
  return appRoutes[0].element;
};

const TestPage = () => {
  if (useLocation().search === "?fail") {
    throw new Error("private diagnostic");
  }
  return <Outlet />;
};

const renderFailures = (beforeFailure?: Promise<undefined>) => {
  const [root] = appRoutes;
  const pages = root.children?.[0];
  router = createHashRouter([
    {
      ...root,
      index: false,
      element: <TestShell />,
      children: [
        {
          ...pages,
          index: false,
          element: <TestPage />,
          children: [
            ...(pages?.children ?? []),
            {
              path: "missing-chunk",
              lazy: async () => {
                await beforeFailure;
                throw new TypeError(
                  "Failed to fetch dynamically imported module: private-module"
                );
              },
            },
          ],
        },
      ],
    },
  ]);
  render(<App router={router} />);
};

/** A window of the given width: every max-width query at or above it matches. */
const stubWidth = (initialWidth: number) => {
  let width = initialWidth;
  const changes = new EventTarget();
  vi.stubGlobal("matchMedia", (query: string) => {
    const match = /max-width: (?<width>\d+)px/u.exec(query);
    return {
      get matches() {
        return match ? Number(match.groups?.width) >= width : false;
      },
      addEventListener: changes.addEventListener.bind(changes),
      removeEventListener: changes.removeEventListener.bind(changes),
    };
  });
  return (nextWidth: number) =>
    act(() => {
      width = nextWidth;
      changes.dispatchEvent(new Event("change"));
    });
};

const stubFetch = (respond: (path: string, init?: RequestInit) => unknown) => {
  vi.stubGlobal(
    "fetch",
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const path = String(input);
      const body = respond(path, init);
      if (body === null || body === undefined) {
        throw new Error(`Unexpected request ${path}`);
      }
      return body instanceof Response ? body : Response.json(body);
    })
  );
};

const stubHouseholdFetch = (shell?: Response) => {
  stubFetch((path) => {
    if (path === "/") {
      return shell;
    }
    if (path === "/readyz") {
      return { status: "ready" };
    }
    if (path === "/healthz") {
      return { status: "ok" };
    }
    if (path === "/v1/agent/conversations") {
      return { conversations: [] };
    }
    if (path.startsWith("/v1/devices?")) {
      return { items: [] };
    }
    if (path.startsWith("/v1/devices/dev_lamp?")) {
      return { id: "dev_lamp", name: "Hall lamp", kind: "light", entities: [] };
    }
    return null;
  });
};

const dashboardDefinition = {
  schema_version: 1,
  catalog_version: "hearth.dashboard/v1",
  title: "Warm house",
  spec: {
    root: "heading",
    elements: { heading: { type: "Heading", props: { text: "Hello home" } } },
  },
};

const stubConversationHistoryFetch = (extraConversations = 0) => {
  stubFetch((path) => {
    if (path === "/readyz") {
      return { status: "ready" };
    }
    if (path === "/v1/agent/conversations") {
      return {
        conversations: [
          {
            id: "c1",
            created_at: "",
            message_count: 1,
            preview: "Kitchen lights",
          },
          ...Array.from({ length: extraConversations }, (_, index) => ({
            id: `room-${index}`,
            created_at: "",
            message_count: 1,
            preview: `Room ${index} temperature`,
          })),
        ],
      };
    }
    if (path === "/v1/agent/conversations/c1/messages") {
      return {
        messages: [
          {
            message_id: 1,
            role: "user",
            content: "Kitchen lights?",
            created_at: "",
          },
        ],
      };
    }
    return null;
  });
};

const getHearthNavigation = () =>
  screen.getByRole("complementary", {
    name: "Hearth navigation",
  });

const findRecentFilter = () =>
  screen.findByRole("searchbox", { name: "Search conversations" });

const openRecent = async () => {
  const toggle = await screen.findByRole("button", {
    name: "Recent conversation history",
  });
  fireEvent.click(toggle);
  return within(await screen.findByRole("region", { name: "Recent" }));
};

const stubBackgroundConversation = () => {
  let created = false;
  let finished = false;
  let signal: AbortSignal | undefined;
  let stream: ReadableStreamDefaultController<Uint8Array> | undefined;

  stubFetch((path, init) => {
    if (path === "/v1/agent/conversations" && init?.method === "POST") {
      created = true;
      return { id: "c-new" };
    }
    if (path.endsWith("/messages/stream")) {
      signal = init?.signal as AbortSignal;
      return new Response(
        new ReadableStream({
          start(controller) {
            stream = controller;
          },
        })
      );
    }
    if (path === "/readyz") {
      return { status: "ready" };
    }
    if (path === "/v1/agent/conversations") {
      return {
        conversations: created
          ? [
              {
                id: "c-new",
                created_at: "",
                message_count: 1,
                preview: "Background question",
              },
            ]
          : [],
      };
    }
    if (path.endsWith("/messages")) {
      return {
        messages: [
          {
            message_id: 1,
            role: "user",
            content: "Background question",
            created_at: "",
          },
          ...(finished
            ? [
                {
                  message_id: 2,
                  role: "assistant",
                  content: "Finished in the background.",
                  created_at: "",
                },
              ]
            : []),
        ],
      };
    }
    if (path === "/v1/dashboards") {
      return { items: [] };
    }
    return null;
  });

  const finish = async () => {
    const controller = stream;
    if (!controller) {
      throw new Error("Background stream was not opened");
    }
    await act(() => {
      finished = true;
      controller.enqueue(
        new TextEncoder().encode(
          'data: {"type":"turn.finished","reply":"Finished in the background."}\n\n'
        )
      );
      controller.close();
    });
  };

  return { finish, getSignal: () => signal };
};

const stubPhoneDashboardFetch = (
  readiness = Response.json({ status: "not_ready" }, { status: 503 })
) => {
  stubFetch((path, init) => {
    if (path === "/readyz") {
      return readiness.clone();
    }
    if (path === "/v1/agent/conversations") {
      return {
        conversations: [
          {
            id: "c1",
            created_at: new Date().toISOString(),
            message_count: 1,
            preview: "Kitchen lights",
          },
        ],
      };
    }
    if (path === "/v1/dashboards/dash-1") {
      return {
        id: "dash-1",
        revision: init?.method === "PUT" ? 2 : 1,
        definition: init?.body
          ? JSON.parse(String(init.body)).definition
          : dashboardDefinition,
        created_at: "",
        updated_at: "",
      };
    }
    return null;
  });
  window.location.hash = "#/dashboards/dash-1";
};

describe(App, () => {
  beforeEach(() =>
    vi.stubGlobal(
      "ResizeObserver",
      class {
        targets = new Set<Element>();

        observe(target: Element) {
          this.targets.add(target);
        }

        unobserve(target: Element) {
          this.targets.delete(target);
        }

        disconnect() {
          this.targets.clear();
        }
      }
    )
  );
  afterEach(() => {
    cleanup();
    router?.dispose();
    router = undefined;
    vi.unstubAllGlobals();
    localStorage.clear();
    window.location.hash = "";
  });

  it("offers a way home from a bad hash without exposing the address", async () => {
    stubHouseholdFetch();
    window.location.hash = "#/obsolete/private-address";
    renderApp();
    const alert = await screen.findByRole("alert");
    expect(
      within(alert).getByRole("heading", { name: "Page not found" })
    ).toBeTruthy();
    expect(screen.queryByText(/private-address/u)).toBeNull();
    fireEvent.click(screen.getByRole("link", { name: "Go home" }));
    await screen.findByRole("textbox", { name: "Ask Hearth" });
    expect(window.location.hash).toBe("#/");
  });

  it("omits Development navigation on an unknown phone route", async () => {
    stubHouseholdFetch();
    stubWidth(390);
    window.location.hash = "#/devices/obsolete/extra";
    renderApp();
    await screen.findByRole("alert");
    expect(screen.getByRole("banner").textContent).toContain("Page not found");
    expect(
      screen.queryByRole("combobox", { name: "Development page" })
    ).toBeNull();
    expect(screen.queryByText("Devices")).toBeNull();
  });

  it("keeps the edited dashboard and leave confirmation after a child throws", async () => {
    stubPhoneDashboardFetch();
    renderFailures();
    const sidebar = await screen.findByRole("navigation", {
      name: "Main navigation",
    });
    fireEvent.click(await screen.findByRole("button", { name: "Edit" }));
    fireEvent.input(screen.getByRole("textbox", { name: "Dashboard title" }), {
      target: { value: "Evening lights" },
    });
    await act(() => router?.navigate("?fail"));
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toBe("Could not display this page");
    expect(screen.queryByText(/private diagnostic/u)).toBeNull();
    expect(screen.getByRole("navigation", { name: "Main navigation" })).toBe(
      sidebar
    );
    const home = screen.getByRole("link", { name: "Go home" });
    fireEvent.click(home);
    const dialog = await screen.findByRole("alertdialog", {
      name: "Keep your changes?",
    });
    fireEvent.click(within(dialog).getByRole("button", { name: "Stay" }));
    expect(window.location.hash).toBe("#/dashboards/dash-1?fail");
    fireEvent.click(home);
    fireEvent.click(await screen.findByRole("button", { name: "Save" }));
    await screen.findByRole("textbox", { name: "Ask Hearth" });
    const update = vi
      .mocked(fetch)
      .mock.calls.find(([, init]) => init?.method === "PUT");
    expect(JSON.parse(String(update?.[1]?.body))).toMatchObject({
      definition: { title: "Evening lights" },
    });
  });

  it("shows progress while opening a device directly from its hash", async () => {
    stubHouseholdFetch();
    window.location.hash = "#/devices/dev_lamp?source=home";
    renderApp();
    expect(screen.getByRole("status").textContent).toBe("Loading page…");
    await screen.findByText(/dev_lamp · kind=light/u);
    expect(screen.queryByText("Loading page…")).toBeNull();
    expect(window.location.hash).toBe("#/devices/dev_lamp?source=home");
  });

  it("keeps Home visible during navigation and recovers from a failed import", async () => {
    stubHouseholdFetch();
    const gate = Promise.withResolvers<undefined>();
    renderFailures(gate.promise);
    const prompt = await screen.findByRole("textbox", { name: "Ask Hearth" });
    act(() => {
      void router?.navigate("/missing-chunk");
    });
    await screen.findByText("Loading page…");
    expect(prompt.isConnected).toBeTruthy();
    gate.resolve(undefined);
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain("Could not load this page");
    expect(screen.queryByText("Loading page…")).toBeNull();
    fireEvent.click(screen.getByRole("link", { name: "Go home" }));
    await screen.findByRole("textbox", { name: "Ask Hearth" });
  });

  it("warns before a manual reload when a route import rejects", async () => {
    stubHouseholdFetch();
    window.location.hash = "#/missing-chunk";
    renderFailures();
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain("You may lose unsaved changes");
    expect(screen.queryByText(/private-module/u)).toBeNull();
    expect(screen.getByRole("button", { name: "Reload Hearth" })).toBeTruthy();
    expect(
      screen.getByRole("navigation", { name: "Main navigation" })
    ).toBeTruthy();
    fireEvent.click(screen.getByRole("link", { name: "Go home" }));
    await screen.findByRole("textbox", { name: "Ask Hearth" });
  });

  it.each([
    { entry: "/assets/index-new.js", status: 200, reload: true },
    { entry: "/assets/index-new.js", status: 503, reload: false },
    { entry: "./assets/index-old.js", status: 200, reload: false },
    { entry: "https://other.test/assets/index.js", status: 200, reload: false },
  ])(
    "checks $entry from HTTP $status after an opaque import failure",
    async ({ entry, status, reload }) => {
      const script = document.createElement("script");
      script.type = "module";
      script.src = "/assets/index-old.js";
      document.head.append(script);
      try {
        const shell = new Response(
          `<script type="module" src="${entry}"></script>`,
          { headers: { "Content-Type": "text/html; charset=utf-8" }, status }
        );
        stubHouseholdFetch(shell);
        const gate = Promise.withResolvers<undefined>();
        renderFailures(gate.promise);
        await screen.findByRole("textbox", { name: "Ask Hearth" });
        await act(async () => {
          const navigation = router?.navigate("/missing-chunk");
          gate.reject(new TypeError("Load failed"));
          await navigation;
        });
        const alert = screen.getByRole("alert");
        expect(alert.textContent).toContain(
          reload
            ? "You may lose unsaved changes"
            : "Could not display this page"
        );
        const button = screen.queryByRole("button", { name: "Reload Hearth" });
        expect(Boolean(button)).toBe(reload);
        expect(fetch).toHaveBeenCalledWith(
          "/",
          expect.objectContaining({ cache: "no-cache" })
        );
      } finally {
        script.remove();
      }
    }
  );

  it("can return home when the shell itself fails", async () => {
    stubHouseholdFetch();
    window.location.hash = "#/broken-shell";
    renderFailures();
    const main = within(await screen.findByRole("main"));
    expect(main.getByRole("alert").textContent).toContain(
      "Could not open Hearth"
    );
    expect(screen.queryByRole("navigation")).toBeNull();
    expect(screen.queryByText(/private diagnostic/u)).toBeNull();
    fireEvent.click(main.getByRole("link", { name: "Go home" }));
    await screen.findByRole("navigation", { name: "Main navigation" });
  });

  it("shows the Home workspace with server status in the sidebar", async () => {
    stubWidth(900);
    stubHouseholdFetch();
    renderApp();
    await expect(
      screen.findByRole("heading", { name: "Home workspace" })
    ).resolves.toBeTruthy();
    expect(
      screen
        .getByRole("navigation", { name: "Main navigation" })
        .nextElementSibling?.contains(
          screen.getByRole("button", { name: "Recent conversation history" })
        )
    ).toBeTruthy();
    expect(
      screen.queryByRole("button", { name: "Connection settings" })
    ).toBeNull();
    await expect(
      screen.findByText("Ready", { exact: true })
    ).resolves.toBeTruthy();
    expect(
      within(
        screen.getByRole("complementary", { name: "Hearth navigation" })
      ).getByRole("status").textContent
    ).toBe("Hearth Ready");
  });

  it("keeps connection setup in Development, not the household workspace", async () => {
    stubWidth(900);
    stubHouseholdFetch();
    renderApp();
    await screen.findByRole("heading", { name: "Home workspace" });
    fireEvent.click(screen.getByRole("link", { name: "Development" }));
    await expect(screen.findByText("No devices.")).resolves.toBeTruthy();
    expect(
      screen.getAllByRole("button", { name: "Connection settings" })
    ).toHaveLength(1);
    fireEvent.click(screen.getByRole("link", { name: "Home" }));
    await expect(
      screen.findByRole("heading", { name: "Home workspace" })
    ).resolves.toBeTruthy();
    expect(
      screen.queryByRole("button", { name: "Connection settings" })
    ).toBeNull();
  });

  it("keeps hash navigation and browser Back working after StrictMode effect replay", async () => {
    stubHouseholdFetch();
    renderApp(true);
    await screen.findByRole("heading", { name: "Home workspace" });
    fireEvent.click(screen.getByRole("link", { name: "Development" }));
    await expect(
      screen.findByRole("heading", { name: "Devices" })
    ).resolves.toBeTruthy();
    await act(() => {
      window.history.back();
    });
    await expect(
      screen.findByRole("heading", { name: "Home workspace" })
    ).resolves.toBeTruthy();
    expect(screen.queryByRole("heading", { name: "Devices" })).toBeNull();
  });

  it("narrows the sidebar to a rail beside a canvas below 1280px", async () => {
    // A 1100px window: wider than the 980px rail breakpoint, narrower than 1280px.
    stubWidth(1100);
    stubFetch((path) => {
      if (path === "/readyz") {
        return { status: "ready" };
      }
      if (path === "/v1/agent/conversations") {
        return { conversations: [] };
      }
      if (path === "/v1/dashboards/dash-1") {
        return {
          id: "dash-1",
          revision: 1,
          definition: dashboardDefinition,
          created_at: "",
          updated_at: "",
        };
      }
      return null;
    });
    window.location.hash = "#/dashboards/dash-1";
    renderApp();
    const ask = await screen.findByRole("button", {
      name: "Ask Hearth to change",
    });
    // A dashboard page has no conversation beside it, so it keeps the full sidebar.
    expect(getHearthNavigation().dataset.nav).toBe("full");
    fireEvent.click(ask);
    await expect(
      screen.findByRole("heading", { name: "Home workspace" })
    ).resolves.toBeTruthy();
    expect(getHearthNavigation().dataset.nav).toBe("rail");
    fireEvent.click(screen.getByRole("button", { name: "Close view" }));
    await waitFor(() => expect(getHearthNavigation().dataset.nav).toBe("full"));
    window.location.hash = "";
  });

  it("lists recent conversations and marks the open one", async () => {
    stubWidth(900);
    stubConversationHistoryFetch();
    renderApp();
    const initial = await openRecent();
    fireEvent.click(
      await initial.findByRole("link", { name: "Kitchen lights" })
    );
    await expect(screen.findByText("Kitchen lights?")).resolves.toBeTruthy();
    const recent = await openRecent();
    expect(
      recent
        .getByRole("link", { name: "Kitchen lights" })
        .getAttribute("aria-current")
    ).toBe("page");
  });

  it("keeps the Recent filter when switching between full, rail and phone navigation", async () => {
    const resize = stubWidth(1100);
    stubConversationHistoryFetch(12);
    renderApp();
    const expectFilter = async (query: string, title: string) => {
      await expect(findRecentFilter()).resolves.toHaveProperty("value", query);
      const recent = within(screen.getByRole("region", { name: "Recent" }));
      expect(
        recent.getAllByRole("link").map((link) => link.textContent)
      ).toStrictEqual([title]);
    };

    fireEvent.input(await findRecentFilter(), { target: { value: "kitchen" } });
    await resize(900);
    await openRecent();
    await expectFilter("kitchen", "Kitchen lights");
    await resize(390);
    fireEvent.click(
      await screen.findByRole("button", { name: "Open navigation" })
    );
    await expectFilter("kitchen", "Kitchen lights");

    fireEvent.input(await findRecentFilter(), { target: { value: "room 3" } });
    await resize(900);
    await openRecent();
    await expectFilter("room 3", "Room 3 temperature");
    await resize(1100);
    await expectFilter("room 3", "Room 3 temperature");
    fireEvent.click(screen.getByRole("button", { name: "Clear search" }));
    await expect(findRecentFilter()).resolves.toHaveProperty("value", "");
    const recent = within(screen.getByRole("region", { name: "Recent" }));
    expect(recent.getAllByRole("link")).toHaveLength(13);
  });

  it("moves focus into the Recent drawer and closes it with Escape", async () => {
    stubWidth(900);
    stubConversationHistoryFetch();
    renderApp();
    const link = await screen.findByText("Kitchen lights", { selector: "a" });
    expect(screen.queryByRole("region", { name: "Recent" })).toBeNull();
    const toggle = screen.getByRole("button", {
      name: "Recent conversation history",
    });
    fireEvent.click(toggle);
    await waitFor(() => expect(document.activeElement).toBe(link));
    fireEvent.keyDown(link, { key: "Escape" });
    expect(toggle.getAttribute("aria-expanded")).toBe("false");
    await waitFor(() => expect(document.activeElement).toBe(toggle));
  });

  it("starts a new conversation and clears an unsent draft", async () => {
    stubWidth(900);
    stubConversationHistoryFetch();
    renderApp();
    const initial = await openRecent();
    fireEvent.click(
      await initial.findByRole("link", { name: "Kitchen lights" })
    );
    await screen.findByText("Kitchen lights?");
    fireEvent.click(screen.getByRole("button", { name: "New conversation" }));
    await expect(
      screen.findByText("What would make home feel better?")
    ).resolves.toBeTruthy();
    const recent = await openRecent();
    expect(
      recent
        .getByRole("link", { name: "Kitchen lights" })
        .getAttribute("aria-current")
    ).toBeNull();
    fireEvent.click(
      recent.getByRole("button", { name: "Close recent conversations" })
    );
    const prompt = await screen.findByRole("textbox", { name: "Ask Hearth" });
    fireEvent.input(prompt, { target: { value: "Unsent draft" } });
    fireEvent.click(screen.getByRole("button", { name: "New conversation" }));
    await waitFor(() =>
      expect(
        screen.getByRole("textbox", { name: "Ask Hearth" })
      ).toHaveProperty("value", "")
    );
  });

  it("publishes a new conversation immediately and lists it in Recent", async () => {
    stubBackgroundConversation();
    renderApp();
    const prompt = await screen.findByRole("textbox", { name: "Ask Hearth" });
    fireEvent.input(prompt, { target: { value: "Background question" } });
    fireEvent.click(screen.getByRole("button", { name: "Send message" }));
    await expect(
      screen.findByText("Looking through your home…")
    ).resolves.toBeTruthy();
    await waitFor(() =>
      expect(window.location.hash).toBe("#/conversations/c-new")
    );
    const recent = within(screen.getByRole("region", { name: "Recent" }));
    await expect(
      recent.findByRole("link", { name: "Background question" })
    ).resolves.toBeTruthy();
    expect(
      screen.getByRole("button", { name: "New conversation" })
    ).toHaveProperty("disabled", false);
  });

  it("keeps a reply running after leaving Home and delivers it on return", async () => {
    const background = stubBackgroundConversation();
    renderApp();
    const prompt = await screen.findByRole("textbox", { name: "Ask Hearth" });
    fireEvent.input(prompt, { target: { value: "Background question" } });
    fireEvent.click(screen.getByRole("button", { name: "Send message" }));
    await waitFor(() => expect(background.getSignal()).toBeDefined());
    fireEvent.click(screen.getByRole("link", { name: "Dashboards" }));
    await expect(
      screen.findByRole("heading", { level: 1, name: "Dashboards" })
    ).resolves.toBeTruthy();
    expect(background.getSignal()).toMatchObject({ aborted: false });

    vi.mocked(fetch).mockClear();
    await background.finish();
    await waitFor(() => {
      const paths = vi.mocked(fetch).mock.calls.map(([path]) => String(path));
      expect(paths).toContain("/v1/agent/conversations/c-new/messages");
    });
    expect(window.location.hash).toBe("#/dashboards");
    const recent = within(screen.getByRole("region", { name: "Recent" }));
    fireEvent.click(recent.getByRole("link", { name: "Background question" }));
    await expect(
      within(screen.getByRole("log")).findByText("Finished in the background.")
    ).resolves.toBeTruthy();
    expect(background.getSignal()).toMatchObject({ aborted: false });
  });

  it("warns on the phone menu when Hearth returns an unfamiliar status", async () => {
    stubWidth(390);
    stubPhoneDashboardFetch(Response.json({ status: "unexpected" }));
    renderApp();
    await expect(
      screen.findByRole("button", {
        name: "Open navigation, Hearth Unavailable",
      })
    ).resolves.toBeTruthy();
  });

  it("puts all navigation in one drawer behind a phone bar", async () => {
    stubWidth(390);
    stubPhoneDashboardFetch();
    const { container } = renderApp();
    const bar = within(screen.getByRole("banner"));
    await expect(bar.findByText("Dashboards")).resolves.toBeTruthy();
    const menu = await bar.findByRole("button", {
      name: "Open navigation, Hearth Limited",
    });
    expect(container.contains(screen.getByRole("main"))).toBeTruthy();
    fireEvent.click(menu);
    expect(menu.getAttribute("aria-expanded")).toBe("true");
    await waitFor(() =>
      expect(document.activeElement).toBe(
        screen.getByRole("button", { name: "Close navigation" })
      )
    );
    await waitFor(() => expect(container.inert).toBeTruthy());
    const drawer = within(
      screen.getByRole("complementary", { name: "Hearth navigation" })
    );
    await expect(
      drawer.findByRole("link", { name: "Kitchen lights" })
    ).resolves.toBeTruthy();
  });

  it("closes the phone drawer with Escape and restores focus", async () => {
    stubWidth(390);
    stubPhoneDashboardFetch();
    const { container } = renderApp();
    const bar = within(screen.getByRole("banner"));
    const menu = await bar.findByRole("button", {
      name: "Open navigation, Hearth Limited",
    });
    expect(container.contains(screen.getByRole("main"))).toBeTruthy();
    fireEvent.click(menu);
    expect(menu.getAttribute("aria-expanded")).toBe("true");
    await waitFor(() => expect(container.inert).toBeTruthy());
    fireEvent.keyDown(
      screen.getByRole("button", { name: "Close navigation" }),
      { key: "Escape" }
    );
    expect(menu.getAttribute("aria-expanded")).toBe("false");
    await waitFor(() => expect(container.inert).toBeFalsy());
    await waitFor(() => expect(document.activeElement).toBe(menu));
  });

  it("closes the phone drawer from its Close button", async () => {
    stubWidth(390);
    stubPhoneDashboardFetch();
    renderApp();
    const bar = within(screen.getByRole("banner"));
    const menu = await bar.findByRole("button", {
      name: "Open navigation, Hearth Limited",
    });
    fireEvent.click(menu);
    expect(menu.getAttribute("aria-expanded")).toBe("true");
    const drawer = within(
      screen.getByRole("complementary", { name: "Hearth navigation" })
    );
    fireEvent.click(drawer.getByRole("button", { name: "Close navigation" }));
    expect(menu.getAttribute("aria-expanded")).toBe("false");
    await waitFor(() => expect(document.activeElement).toBe(menu));
  });

  it("replaces the page name with the panel switch and closes the drawer when choosing the open page", async () => {
    stubWidth(390);
    stubPhoneDashboardFetch();
    renderApp();
    const bar = within(screen.getByRole("banner"));
    const menu = await bar.findByRole("button", {
      name: "Open navigation, Hearth Limited",
    });
    fireEvent.click(
      await screen.findByRole("button", { name: "Ask Hearth to change" })
    );
    const panels = await bar.findByRole("radiogroup", {
      name: "Workspace panels",
    });
    expect(within(panels).getByRole("radio", { name: "Canvas" })).toBeTruthy();
    fireEvent.click(menu);
    const drawer = within(
      screen.getByRole("complementary", { name: "Hearth navigation" })
    );
    fireEvent.click(drawer.getByRole("link", { name: "Home" }));
    expect(menu.getAttribute("aria-expanded")).toBe("false");
  });

  it("focuses the Recent heading while loading and restores focus on Close", async () => {
    stubWidth(900);
    const history = Promise.withResolvers<Response>();
    vi.stubGlobal(
      "fetch",
      vi.fn<typeof fetch>((input) =>
        String(input) === "/v1/agent/conversations"
          ? history.promise
          : Promise.resolve(Response.json({ status: "ready" }))
      )
    );
    renderApp();
    const toggle = await screen.findByRole("button", {
      name: "Recent conversation history",
    });
    fireEvent.click(toggle);
    await waitFor(() =>
      expect(document.activeElement).toBe(
        screen.getByRole("heading", { name: "Recent" })
      )
    );
    fireEvent.click(
      screen.getByRole("button", { name: "Close recent conversations" })
    );
    history.resolve(Response.json({ conversations: [] }));
    expect(toggle.getAttribute("aria-expanded")).toBe("false");
    await waitFor(() => expect(document.activeElement).toBe(toggle));
  });
});
