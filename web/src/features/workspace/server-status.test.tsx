import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";

import { setBaseUrl } from "../../api/client";
import { HearthQueryProvider } from "../../api/query-provider";
import { DevelopmentShell } from "./development-shell";
import { ServerStatus } from "./server-status";
import { WorkspaceProvider } from "./workspace";

type FetchStub = (input: RequestInfo | URL) => Response | Promise<Response>;

const json = (body: unknown, status = 200) => Response.json(body, { status });

const expectStatus = (label: string) => {
  expect(screen.getByRole("status").textContent).toBe(`Hearth ${label}`);
};

const advance = async (ms: number) => {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(ms);
  });
};

describe("server status", () => {
  afterEach(() => {
    cleanup();
    setBaseUrl("");
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it("keeps the status hidden and empty until the first check settles", async () => {
    const check = Promise.withResolvers<Response>();
    vi.stubGlobal(
      "fetch",
      vi.fn<FetchStub>(() => check.promise)
    );
    render(<ServerStatus />, {
      reactStrictMode: true,
      wrapper: HearthQueryProvider,
    });
    expect(screen.queryByRole("status")).toBeNull();
    const slot = screen.getByRole("status", { hidden: true });
    expect(slot.textContent).toBe("");
    expect(slot.getAttribute("aria-busy")).toBe("true");
    await act(() => check.resolve(json({ status: "ready" })));
    await waitFor(() => expectStatus("Ready"));
    expect(slot.getAttribute("aria-busy")).toBe("false");
  });

  it.each([
    [200, "ready", "Ready"],
    [503, "not_ready", "Limited"],
    [200, "not_ready", "Limited"],
    [200, "unexpected", "Unavailable"],
  ])("reports HTTP %i / %s as %s", async (status, value, label) => {
    const fetcher = vi.fn<FetchStub>((_input) =>
      json({ status: value }, status)
    );
    vi.stubGlobal("fetch", fetcher);
    render(<ServerStatus />, {
      reactStrictMode: true,
      wrapper: HearthQueryProvider,
    });
    await waitFor(() => expectStatus(label));
    expect(fetcher.mock.calls[0][0]).toBe("/readyz");
  });

  it.each([
    ['{"status":"not_ready"}', "Limited", "not_ready"],
    ["", "Unavailable", "unreachable"],
    ["<html>Proxy failure</html>", "Unavailable", "unreachable"],
  ])("shows HTTP 503 with %j in both displays", async (body, label, badge) => {
    vi.stubGlobal(
      "fetch",
      vi.fn<FetchStub>((url) =>
        url === "/readyz"
          ? new Response(body, { status: 503 })
          : json({ status: "ok" })
      )
    );
    const router = createMemoryRouter([
      {
        path: "/",
        element: (
          <WorkspaceProvider>
            <ServerStatus />
            <DevelopmentShell />
          </WorkspaceProvider>
        ),
      },
    ]);
    render(<RouterProvider router={router} />, {
      reactStrictMode: true,
      wrapper: HearthQueryProvider,
    });
    fireEvent.click(
      screen.getByRole("button", { name: "Connection settings" })
    );
    await expect(screen.findByText(`readyz: ${badge}`)).resolves.toBeDefined();
    await waitFor(() => expectStatus(label));
  });

  it("does not keep a stale Ready label after a failed check, and recovers", async () => {
    vi.useFakeTimers();
    const fetcher = vi
      .fn<FetchStub>()
      .mockResolvedValueOnce(json({ status: "ready" }))
      .mockRejectedValueOnce(new TypeError("Failed to fetch"))
      .mockResolvedValueOnce(json({ status: "ready" }));
    vi.stubGlobal("fetch", fetcher);
    render(<ServerStatus />, {
      reactStrictMode: true,
      wrapper: HearthQueryProvider,
    });
    await advance(1);
    expectStatus("Ready");
    await advance(10_000);
    expectStatus("Unavailable");
    await advance(10_000);
    expectStatus("Ready");
    expect(fetcher).toHaveBeenCalledTimes(3);
  });

  it("keeps an initial failure visible through a slow retry", async () => {
    vi.useFakeTimers();
    const retry = Promise.withResolvers<Response>();
    const fetcher = vi
      .fn<FetchStub>()
      .mockResolvedValueOnce(json({ status: "not_ready" }, 503))
      .mockReturnValueOnce(retry.promise);
    vi.stubGlobal("fetch", fetcher);
    const { unmount } = render(<ServerStatus />, {
      reactStrictMode: true,
      wrapper: HearthQueryProvider,
    });
    await advance(1);
    expectStatus("Limited");
    await advance(10_000);
    expect(fetcher).toHaveBeenCalledTimes(2);
    expectStatus("Limited");
    await advance(20_000);
    expect(fetcher).toHaveBeenCalledTimes(2);
    expectStatus("Limited");
    retry.resolve(json({ status: "ready" }));
    await advance(1);
    expectStatus("Ready");
    unmount();
    await advance(10_000);
    expect(fetcher).toHaveBeenCalledTimes(2);
  });

  it("keeps the last completed check visible while the next poll is pending", async () => {
    vi.useFakeTimers();
    let next = Promise.withResolvers<Response>();
    const fetcher = vi
      .fn<FetchStub>()
      .mockResolvedValueOnce(json({ status: "ready" }))
      .mockImplementation(() => {
        next = Promise.withResolvers<Response>();
        return next.promise;
      });
    vi.stubGlobal("fetch", fetcher);
    render(<ServerStatus />, {
      reactStrictMode: true,
      wrapper: HearthQueryProvider,
    });
    await advance(1);
    expectStatus("Ready");
    await advance(10_000);
    expect(fetcher).toHaveBeenCalledTimes(2);
    expectStatus("Ready");
    next.resolve(json({ status: "not_ready" }, 503));
    await advance(1);
    expectStatus("Limited");
    await advance(10_000);
    expect(fetcher).toHaveBeenCalledTimes(3);
    expectStatus("Limited");
    next.resolve(json({ status: "ready" }));
    await advance(1);
    expectStatus("Ready");
  });

  it("does not carry a previous server's readiness into a new connection", async () => {
    let next = Promise.withResolvers<Response>();
    const fetcher = vi
      .fn<FetchStub>()
      .mockResolvedValueOnce(json({ status: "ready" }))
      .mockImplementationOnce(() => {
        next = Promise.withResolvers<Response>();
        return next.promise;
      });
    vi.stubGlobal("fetch", fetcher);
    render(<ServerStatus />, {
      reactStrictMode: true,
      wrapper: HearthQueryProvider,
    });
    await waitFor(() => expectStatus("Ready"));
    await act(() => {
      setBaseUrl("http://new-server");
    });
    expect(screen.queryByRole("status")).toBeNull();
    await act(() => next.resolve(json({ status: "not_ready" }, 503)));
    await waitFor(() => expectStatus("Limited"));
    expect(fetcher.mock.calls.map(([url]) => url)).toStrictEqual([
      "/readyz",
      "http://new-server/readyz",
    ]);
  });
});
