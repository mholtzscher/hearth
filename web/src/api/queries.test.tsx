import { focusManager, onlineManager, useQuery } from "@tanstack/react-query";
import { act, cleanup, renderHook, waitFor } from "@testing-library/react";
import { StrictMode } from "react";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { createEntities } from "../../.storybook/fixtures.ts";
import {
  apiFetch,
  ReadFailure,
  setBaseUrl,
  useBaseUrlVersion,
} from "./client.ts";
import { entityListOptions, readyOptions } from "./queries.ts";
import type { EntityListInput } from "./queries.ts";
import { createHearthQueryClient } from "./query-client.ts";
import { HearthQueryProvider } from "./query-provider.tsx";

const firstPage: EntityListInput = { deviceId: null, cursor: null, limit: 50 };
const [row] = createEntities();
const page = (name: string) => Response.json({ items: [{ ...row, name }] });

const strictProvider = ({ children }: { children: ReactNode }) => (
  <StrictMode>
    <HearthQueryProvider>{children}</HearthQueryProvider>
  </StrictMode>
);

const advance = async (ms: number) => {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(ms);
  });
};

describe("pilot queries", () => {
  afterEach(() => {
    cleanup();
    setBaseUrl("");
    focusManager.setFocused(undefined);
    onlineManager.setOnline(true);
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  describe("pilot response contracts", () => {
    it("treats Core's 503 as data only in the readiness query", async () => {
      const body = { status: "not_ready" };
      vi.spyOn(globalThis, "fetch")
        .mockResolvedValueOnce(Response.json(body, { status: 503 }))
        .mockResolvedValueOnce(Response.json(body, { status: 503 }));
      const client = createHearthQueryClient();
      await expect(client.fetchQuery(readyOptions(0))).resolves.toStrictEqual(
        body
      );
      await expect(apiFetch("/readyz")).rejects.toMatchObject({
        name: "ApiError",
        status: 503,
        detail: "HTTP 503",
      });
    });

    it.each([
      [503, ""],
      [503, "<html>Unavailable</html>"],
      [503, '{"status":"ready"}'],
      [503, '{"status":503,"title":"Unavailable"}'],
      [502, '{"status":"not_ready"}'],
    ])("preserves readiness HTTP %i for %j", async (status, body) => {
      vi.spyOn(globalThis, "fetch").mockResolvedValue(
        new Response(body, { status })
      );
      const client = createHearthQueryClient();
      await expect(client.fetchQuery(readyOptions(0))).rejects.toMatchObject({
        name: "ApiError",
        status,
      });
    });

    it("accepts collection State, null cursors and unrecognized readiness strings", async () => {
      const items = createEntities();
      const client = createHearthQueryClient();
      vi.spyOn(globalThis, "fetch")
        .mockResolvedValueOnce(Response.json({ items, next_cursor: null }))
        .mockResolvedValueOnce(Response.json({ status: "starting" }));
      const list = await client.fetchQuery(entityListOptions(0, firstPage));
      expect(list.items).toStrictEqual(await Response.json(items).json());
      expect(list.next_cursor).toBeUndefined();
      await expect(client.fetchQuery(readyOptions(0))).resolves.toStrictEqual({
        status: "starting",
      });
    });

    it.each([
      null,
      {},
      { items: null },
      { items: [], next_cursor: 1 },
      { items: [null] },
      { items: [{ ...row, name: {} }] },
      { items: [{ ...row, availability: { ...row.availability, status: 1 } }] },
      { items: [{ ...row, state: { ...row.state, value: undefined } }] },
      {
        items: [
          {
            ...row,
            quantities: { "": { unit: "K", label: "K", fraction_digits: 101 } },
          },
        ],
      },
    ])("rejects malformed Entity list #%#", async (body) => {
      vi.spyOn(globalThis, "fetch").mockResolvedValue(Response.json(body));
      const client = createHearthQueryClient();
      await expect(
        client.fetchQuery(entityListOptions(0, firstPage))
      ).rejects.toMatchObject({ kind: "invalid-response" });
    });

    it.each(["", "null", "{}", '{"status":true}'])(
      "rejects invalid readiness body %j",
      async (text) => {
        vi.spyOn(globalThis, "fetch").mockResolvedValue(new Response(text));
        const client = createHearthQueryClient();
        await expect(client.fetchQuery(readyOptions(0))).rejects.toMatchObject({
          kind: "invalid-response",
        });
      }
    );

    it("distinguishes a missing list body from a successful empty list", async () => {
      vi.spyOn(globalThis, "fetch")
        .mockResolvedValueOnce(new Response(null, { status: 204 }))
        .mockResolvedValueOnce(Response.json({ items: [] }));
      const client = createHearthQueryClient();
      const options = entityListOptions(0, firstPage);
      await expect(client.fetchQuery(options)).rejects.toBeInstanceOf(
        ReadFailure
      );
      await expect(client.fetchQuery(options)).resolves.toStrictEqual({
        items: [],
      });
    });
  });

  describe("Entity read ownership", () => {
    it("does not dispatch retained options against a different Core", async () => {
      const client = createHearthQueryClient();
      const fetcher = vi
        .spyOn(globalThis, "fetch")
        .mockResolvedValue(page("B"));
      const { result, unmount } = renderHook(useBaseUrlVersion);
      const options = entityListOptions(result.current, firstPage);
      unmount();
      setBaseUrl("http://b");
      await expect(client.fetchQuery(options)).rejects.toMatchObject({
        name: "AbortError",
      });
      expect(fetcher).not.toHaveBeenCalled();
    });

    it("shares an active page and refreshes only the current filter and cursor", async () => {
      const pending = Promise.withResolvers<Response>();
      const next = Promise.withResolvers<Response>();
      const fetcher = vi
        .spyOn(globalThis, "fetch")
        .mockReturnValueOnce(pending.promise)
        .mockReturnValueOnce(next.promise)
        .mockResolvedValueOnce(page("current"))
        .mockResolvedValueOnce(page("refreshed"));
      const { result, rerender } = renderHook(
        (input: EntityListInput) => {
          const version = useBaseUrlVersion();
          const left = useQuery(entityListOptions(version, input));
          const right = useQuery(entityListOptions(version, input));
          return { left, right };
        },
        { wrapper: HearthQueryProvider, initialProps: firstPage }
      );
      await waitFor(() => expect(fetcher).toHaveBeenCalledOnce());
      pending.resolve(page("first"));
      await waitFor(() =>
        expect(result.current).toMatchObject({
          right: { isSuccess: true },
          left: { data: { items: [{ name: "first" }] } },
        })
      );
      rerender({ ...firstPage, cursor: "x+/=" });
      expect(result.current.left.data).toBeUndefined();
      await waitFor(() => expect(fetcher).toHaveBeenCalledTimes(2));
      const filtered = { ...firstPage, deviceId: "  a&b  " };
      rerender(filtered);
      expect(result.current.right.data).toBeUndefined();
      await waitFor(() =>
        expect(result.current.left).toMatchObject({ isSuccess: true })
      );
      expect(fetcher.mock.calls[1][1]?.signal).toMatchObject({ aborted: true });
      await act(async () => {
        next.resolve(page("obsolete"));
        await next.promise;
      });
      expect(result.current.right.data?.items[0].name).toBe("current");
      rerender({ ...filtered, deviceId: "a&b" });
      await act(async () => {
        await result.current.left.refetch({ cancelRefetch: false });
      });
      await waitFor(() =>
        expect(result.current.right.data?.items[0].name).toBe("refreshed")
      );
      expect(fetcher.mock.calls.map(([url]) => url)).toStrictEqual([
        "/v1/entities?limit=50",
        "/v1/entities?limit=50&cursor=x%2B%2F%3D",
        "/v1/entities?limit=50&device_id=a%26b",
        "/v1/entities?limit=50&device_id=a%26b",
      ]);
    });

    it("starts fresh on A → B → A and ignores a late response from B", async () => {
      vi.useFakeTimers();
      setBaseUrl("http://a");
      const pending = Promise.withResolvers<Response>();
      const fetcher = vi
        .spyOn(globalThis, "fetch")
        .mockResolvedValueOnce(page("old A"))
        .mockReturnValueOnce(pending.promise)
        .mockResolvedValueOnce(page("new A"));
      const { result } = renderHook(
        () => useQuery(entityListOptions(useBaseUrlVersion(), firstPage)),
        { wrapper: HearthQueryProvider }
      );
      await advance(1);
      expect(result.current.data?.items[0].name).toBe("old A");
      act(() => setBaseUrl("http://b"));
      expect(result.current.data).toBeUndefined();
      await act(async () => {
        await Promise.resolve();
      });
      act(() => setBaseUrl("http://a"));
      expect({
        data: result.current.data,
        aborted: fetcher.mock.calls[1][1]?.signal?.aborted,
      }).toStrictEqual({ data: undefined, aborted: true });
      await advance(1);
      pending.resolve(page("late B"));
      await advance(1);
      expect(result.current.data?.items[0].name).toBe("new A");
      expect(fetcher.mock.calls.map(([url]) => url)).toStrictEqual([
        "http://a/v1/entities?limit=50",
        "http://b/v1/entities?limit=50",
        "http://a/v1/entities?limit=50",
      ]);
    });

    it("retains a failed refresh's data until an explicit offline retry succeeds", async () => {
      vi.useFakeTimers();
      const retry = Promise.withResolvers<Response>();
      const fetcher = vi
        .spyOn(globalThis, "fetch")
        .mockResolvedValueOnce(page("retained"))
        .mockRejectedValueOnce(new TypeError("offline"))
        .mockReturnValueOnce(retry.promise);
      const { result } = renderHook(
        () => {
          const { data, error, isFetching, isRefetchError, refetch } = useQuery(
            entityListOptions(useBaseUrlVersion(), firstPage)
          );
          return { data, error, isFetching, isRefetchError, refetch };
        },
        { wrapper: strictProvider }
      );
      await advance(1);
      await act(async () => {
        await result.current.refetch({ cancelRefetch: false });
      });
      await advance(30_000);
      expect(fetcher).toHaveBeenCalledTimes(2);
      expect(result.current).toMatchObject({
        isRefetchError: true,
        error: { kind: "network" },
        data: { items: [{ name: "retained" }] },
      });
      onlineManager.setOnline(false);
      act(() => {
        void result.current.refetch({ cancelRefetch: false });
      });
      await advance(1);
      expect(result.current).toMatchObject({
        isFetching: true,
        data: { items: [{ name: "retained" }] },
      });
      retry.resolve(page("updated"));
      await advance(1);
      expect(result.current).toMatchObject({
        error: null,
        data: { items: [{ name: "updated" }] },
      });
      onlineManager.setOnline(true);
      focusManager.setFocused(false);
      focusManager.setFocused(true);
      await advance(30_000);
      expect(fetcher).toHaveBeenCalledTimes(3);
    });
  });

  describe("readiness scheduling", () => {
    it("shares background polls, skips busy ticks and stops on unmount", async () => {
      vi.useFakeTimers();
      focusManager.setFocused(false);
      const poll = Promise.withResolvers<Response>();
      const fetcher = vi
        .spyOn(globalThis, "fetch")
        .mockResolvedValueOnce(Response.json({ status: "ready" }))
        .mockReturnValueOnce(poll.promise)
        .mockResolvedValueOnce(Response.json({ status: "ready" }));
      const { result, unmount } = renderHook(
        () => {
          const version = useBaseUrlVersion();
          return [
            useQuery(readyOptions(version)),
            useQuery(readyOptions(version)),
          ];
        },
        { wrapper: strictProvider }
      );
      await advance(9999);
      expect(fetcher).toHaveBeenCalledOnce();
      await advance(20_001);
      expect({
        requests: fetcher.mock.calls.length,
        fetching: result.current[0].isFetching,
        status: result.current[1].data?.status,
      }).toStrictEqual({ requests: 2, fetching: true, status: "ready" });
      poll.resolve(Response.json({ status: "not_ready" }));
      await advance(1);
      expect(result.current[0].data?.status).toBe("not_ready");
      await advance(10_000);
      expect(fetcher).toHaveBeenCalledTimes(3);
      unmount();
      await advance(30_000);
      expect(fetcher).toHaveBeenCalledTimes(3);
    });

    it("allows initial and manual reads with scheduling paused", async () => {
      vi.useFakeTimers();
      const fetcher = vi
        .spyOn(globalThis, "fetch")
        .mockResolvedValueOnce(Response.json({ status: "ready" }))
        .mockResolvedValueOnce(Response.json({ status: "ready" }));
      const { result } = renderHook(
        () =>
          useQuery({
            ...readyOptions(useBaseUrlVersion()),
            refetchInterval: false,
          }),
        { wrapper: strictProvider }
      );
      await advance(30_000);
      expect(fetcher).toHaveBeenCalledOnce();
      await act(async () => {
        await result.current.refetch({ cancelRefetch: false });
      });
      await advance(30_000);
      expect(fetcher).toHaveBeenCalledTimes(2);
    });
  });
});
