import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
} from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";

import { setBaseUrl } from "../api/client.ts";
import { HearthQueryProvider } from "../api/query-provider.tsx";
import CommandsPage from "./commands-page.tsx";

type FetchMock = (url: string, init: RequestInit) => Promise<Response>;

describe(CommandsPage, () => {
  afterEach(() => {
    cleanup();
    setBaseUrl("");
    localStorage.clear();
    vi.unstubAllGlobals();
  });

  it("drops the selected Command and cursor on Core changes and ignores late reads", async () => {
    const pending = Promise.withResolvers<Response>();
    const command = {
      id: "cmd_old",
      entity_id: "light",
      operation: "turn_on",
      parameters: {},
      status: "requested",
      requested_at: "2026-12-01T10:00:00Z",
      deadline_at: "2026-12-01T10:01:00Z",
    };
    const fetcher = vi.fn<FetchMock>((url) => {
      if (url.includes("cursor=")) {
        return pending.promise;
      }
      if (url.endsWith("/cmd_old")) {
        return Promise.resolve(Response.json(command));
      }
      if (url.startsWith("https://other.test")) {
        return Promise.resolve(
          Response.json({ items: [{ ...command, id: "cmd_new" }] })
        );
      }
      return Promise.resolve(
        Response.json({ items: [], next_cursor: "after/1" })
      );
    });
    vi.stubGlobal("fetch", fetcher);
    render(
      <MemoryRouter initialEntries={["/commands?command_id=cmd_old"]}>
        <CommandsPage />
      </MemoryRouter>,
      { wrapper: HearthQueryProvider }
    );
    await screen.findByText(/Still in flight/u);
    fireEvent.click(await screen.findByRole("button", { name: "Next page" }));
    const page = await vi.waitFor(() => {
      const call = fetcher.mock.calls.find(([url]) =>
        url.endsWith("cursor=after%2F1")
      );
      expect(call).toBeDefined();
      return call;
    });
    act(() => setBaseUrl("https://other.test"));
    await screen.findByText("cmd_new");
    expect(page?.[1].signal?.aborted).toBeTruthy();
    expect(screen.queryByText(/Still in flight/u)).toBeNull();
    expect(
      fetcher.mock.calls
        .map(([url]) => url)
        .filter((url) => url.startsWith("https:"))
    ).toStrictEqual(["https://other.test/v1/commands?limit=50"]);
    await act(async () => {
      pending.resolve(Response.json({ items: [command] }));
      await pending.promise;
    });
    expect(screen.getByText("cmd_new")).toBeTruthy();
  });
});
