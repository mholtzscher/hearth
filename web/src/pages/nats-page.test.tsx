import { act, cleanup, render, screen } from "@testing-library/react";
import { StrictMode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { setBaseUrl } from "../api/client";
import { HearthQueryProvider } from "../api/query-provider";
import NatsPage from "./nats-page";

describe("nats", () => {
  afterEach(() => {
    cleanup();
    setBaseUrl("");
    vi.restoreAllMocks();
    vi.useRealTimers();
  });

  it("polls only server stats across Core changes and retains them on a gateway failure", async () => {
    vi.useFakeTimers();
    const fetch = vi.spyOn(globalThis, "fetch").mockImplementation((url) => {
      if (url === "/nats-monitor/varz") {
        return Promise.resolve(
          Response.json({
            version: "2.10.1",
            uptime: "2h",
            connections: 0,
            total_connections: 0,
            in_msgs: 0,
            out_msgs: 0,
            in_bytes: 0,
            out_bytes: 0,
            mem: 4096,
          })
        );
      }
      return Promise.resolve(Response.json({}));
    });
    render(
      <StrictMode>
        <HearthQueryProvider>
          <NatsPage />
        </HearthQueryProvider>
      </StrictMode>
    );
    await act(() => vi.advanceTimersByTimeAsync(10));
    expect(screen.getByText("2.10.1")).toBeTruthy();
    act(() => setBaseUrl("https://other.test"));
    fetch.mockResolvedValueOnce(
      new Response("<html>gateway</html>", { status: 502 })
    );
    await act(() => vi.advanceTimersByTimeAsync(10_000));
    expect(screen.getByRole("alert").textContent).toContain("HTTP 502");
    expect(screen.getByText("2.10.1")).toBeTruthy();
    expect(fetch.mock.calls.map(([url]) => url)).toStrictEqual([
      "/nats-monitor/varz",
      "/nats-monitor/connz?subs=1",
      "/nats-monitor/jsz?streams=true&consumers=true",
      "/nats-monitor/varz",
    ]);
  });
});
