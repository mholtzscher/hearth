import {
  cleanup,
  fireEvent,
  render as baseRender,
  screen,
  waitFor,
} from "@testing-library/react";
import type { ReactElement } from "react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";

import { AutomationCard } from "./automation-card";
import { readAutomationDocument } from "./document";

const render = (ui: ReactElement) =>
  baseRender(<MemoryRouter>{ui}</MemoryRouter>);

const childID = "aut_01920000-0000-7000-8000-00000000000b";
const source = `{"name":"Hall","enabled":false,"triggers":[],"steps":[{"id":"first","kind":"delay","duration_ms":1000},{"id":"if","kind":"if","conditions":{"id":"test","kind":"expression","expr":"true"},"then":[{"id":"child","kind":"sub_automation","automation_id":"${childID}"}],"else":[{"id":"command","kind":"command","entity_id":"ent_a","operation":"set","parameters":{"number":9007199254740993}}]}]}`;

const installFetch = () => {
  vi.stubGlobal(
    "fetch",
    vi.fn<(input: RequestInfo | URL) => Response>((input) => {
      if (String(input).includes(childID)) {
        return Response.json({ title: "Missing" }, { status: 404 });
      }
      return Response.json({ items: [], next_cursor: null });
    })
  );
};

describe("Automation card", () => {
  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
  });

  it("switches styles without changing a definition and restores focus after a missing child", async () => {
    installFetch();
    render(<AutomationCard document={readAutomationDocument(source)} />);
    fireEvent.click(screen.getByRole("button", { name: "Steps" }));
    expect(
      screen.getByRole("button", { name: "Steps" }).getAttribute("aria-pressed")
    ).toBe("true");
    const opener = screen.getByRole("button", {
      name: `Inspect child ${childID}`,
    });
    fireEvent.click(opener);
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain("Automation not found");
    const arm = opener.closest("details");
    if (arm === null) {
      throw new Error("missing details");
    }
    arm.open = false;
    fireEvent.click(screen.getByRole("button", { name: "Close preview" }));
    await waitFor(() => expect(document.activeElement).toBe(opener));
    expect(arm.open).toBeTruthy();
    const exactDefinition =
      document.querySelector('[data-slot="automation-code-block"]')
        ?.textContent ?? "";
    for (const text of ['\n  "steps": [', "9007199254740993"]) {
      expect(exactDefinition).toContain(text);
    }
    expect(exactDefinition.replaceAll(/\s+/gu, "")).toBe(
      source.replaceAll(/\s+/gu, "")
    );
  });
});
