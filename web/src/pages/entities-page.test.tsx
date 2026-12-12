import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";

import { deviceId, fixtureEntity } from "../../.storybook/fixtures";
import { setBaseUrl } from "../api/client";
import { HearthQueryProvider } from "../api/query-provider";
import EntitiesPage from "./entities-page";

const page = (name: string, cursor?: string) =>
  Response.json({
    items: [fixtureEntity(4, { name })],
    next_cursor: cursor,
  });

const renderPage = () =>
  render(
    <MemoryRouter>
      <EntitiesPage />
    </MemoryRouter>,
    { wrapper: HearthQueryProvider }
  );

const click = (name: string) =>
  fireEvent.click(screen.getByRole("button", { name }));
const findRow = (name: string) => screen.findByRole("link", { name });
const firstPage = "/v1/entities?limit=50";
const filter = `&device_id=${deviceId(4)}`;

const expectNoWarning = () => {
  expect(screen.queryByRole("alert")).toBeNull();
  expect(screen.queryByText(/Entities not refreshed/u)).toBeNull();
};

describe("Entities", () => {
  afterEach(() => {
    cleanup();
    setBaseUrl("");
    vi.restoreAllMocks();
  });

  it.each(["Enter", "Apply"])(
    "%s applies the trimmed filter from page one and ignores a late page",
    async (action) => {
      const late = Promise.withResolvers<Response>();
      const fetch = vi
        .spyOn(globalThis, "fetch")
        .mockResolvedValueOnce(page("First", "next/+"))
        .mockReturnValueOnce(late.promise)
        .mockResolvedValueOnce(page("Filtered"));
      renderPage();
      await findRow("First");
      const field = screen.getByRole("textbox", { name: "device_id filter" });
      fireEvent.change(field, { target: { value: `  ${deviceId(4)}  ` } });
      click("Next page");
      expect(screen.queryByRole("table")).toBeNull();
      await waitFor(() => expect(fetch).toHaveBeenCalledTimes(2));
      if (action === "Enter") {
        fireEvent.keyDown(field, { key: "Enter" });
      } else {
        click("Apply");
      }
      await findRow("Filtered");
      await act(async () => {
        late.resolve(page("Late"));
        await late.promise;
      });
      expect(screen.getByRole("link", { name: "Filtered" })).toBeTruthy();
      expect(screen.queryByRole("link", { name: "Late" })).toBeNull();
      expect(fetch.mock.calls.map(([url]) => url)).toStrictEqual([
        firstPage,
        `${firstPage}&cursor=next%2F%2B`,
        `${firstPage}${filter}`,
      ]);
    }
  );

  it("keeps the applied filter but resets the cursor on each Core change", async () => {
    setBaseUrl("http://a");
    const back = Promise.withResolvers<Response>();
    const fetch = vi
      .spyOn(globalThis, "fetch")
      .mockResolvedValueOnce(page("Initial"))
      .mockResolvedValueOnce(page("A", "second"))
      .mockResolvedValueOnce(page("A second"))
      .mockResolvedValueOnce(page("B"))
      .mockReturnValueOnce(back.promise);
    renderPage();
    await findRow("Initial");
    fireEvent.change(screen.getByRole("textbox"), {
      target: { value: deviceId(4) },
    });
    click("Apply");
    await findRow("A");
    click("Next page");
    await findRow("A second");
    act(() => setBaseUrl("http://b"));
    expect(screen.queryByRole("table")).toBeNull();
    await findRow("B");
    act(() => setBaseUrl("http://a"));
    expect(screen.queryByRole("table")).toBeNull();
    back.resolve(page("New A"));
    await findRow("New A");
    expect(fetch.mock.calls.map(([url]) => url)).toStrictEqual([
      `http://a${firstPage}`,
      `http://a${firstPage}${filter}`,
      `http://a${firstPage}&cursor=second${filter}`,
      `http://b${firstPage}${filter}`,
      `http://a${firstPage}${filter}`,
    ]);
  });

  it("marks retained rows after a failed refresh and clears the warning on retry", async () => {
    const retry = Promise.withResolvers<Response>();
    const fetch = vi
      .spyOn(globalThis, "fetch")
      .mockResolvedValueOnce(page("Last result"))
      .mockResolvedValueOnce(new Response(null, { status: 503 }))
      .mockReturnValueOnce(retry.promise);
    renderPage();
    await findRow("Last result");
    click("Refresh");
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain("503");
    expect(screen.getByText(/Entities not refreshed/u)).toBeTruthy();
    expect(screen.getByRole("link", { name: "Last result" })).toBeTruthy();
    click("Refresh");
    await screen.findByText("Loading…");
    expectNoWarning();
    expect(screen.getByRole("link", { name: "Last result" })).toBeTruthy();
    retry.resolve(page("Updated"));
    await findRow("Updated");
    expectNoWarning();
    expect(fetch).toHaveBeenCalledTimes(3);
  });
});
