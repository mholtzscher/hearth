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

import { HearthQueryProvider } from "../../api/query-provider";
import { AutomationCard } from "./automation-card";
import { readAutomationDocument } from "./document";

const render = (ui: ReactElement) =>
  baseRender(<MemoryRouter>{ui}</MemoryRouter>, {
    wrapper: HearthQueryProvider,
  });

const childID = "aut_01920000-0000-7000-8000-00000000000b";
const source = `{
  "name":"Hall","enabled":false,"triggers":[],
  "steps":[
    {"id":"first","kind":"delay","duration_ms":1000},
    {"id":"if","kind":"if","conditions":{"id":"test","kind":"expression","expr":"true"},
     "then":[{"id":"choose","kind":"choose","branches":[{
       "id":"light",
       "conditions":{"id":"power","kind":"entity_state","entity_id":"ent_b","value_pointer":"","operator":"eq","operand":true},
       "steps":[{"id":"child","kind":"sub_automation","automation_id":"${childID}"}]
     }]}],
     "else":[{"id":"command","kind":"command","entity_id":"ent_a","operation":"set","parameters":{"number":9007199254740993}}]}
  ]
}`;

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

const collapsePreviewBranches = () => {
  const path = screen.getByRole("button", { name: "Path 1 · 1 Step" });
  const arm = screen.getByRole("button", { name: "Then · true · 1 Step" });
  const link = screen.getByRole("link", { name: "ent_b" });
  expect(link.getAttribute("href")).toBe("/entities/ent_b");
  expect(path.contains(link)).toBeFalsy();
  fireEvent.click(path);
  expect(path.getAttribute("aria-expanded")).toBe("false");
  expect(screen.getByRole("link", { name: "ent_b" })).toBe(link);
  fireEvent.click(arm);
  expect(arm.getAttribute("aria-expanded")).toBe("false");
  return { arm, path };
};

const expectOriginalDefinition = () => {
  const exactDefinition =
    document.querySelector('[data-slot="automation-code-block"]')
      ?.textContent ?? "";
  for (const text of ['\n  "steps": [', "9007199254740993"]) {
    expect(exactDefinition).toContain(text);
  }
  expect(exactDefinition.replaceAll(/\s+/gu, "")).toBe(
    source.replaceAll(/\s+/gu, "")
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
    fireEvent.click(screen.getByRole("radio", { name: "Steps" }));
    expect(
      screen.getByRole("radio", { name: "Steps" }).getAttribute("aria-checked")
    ).toBe("true");
    const opener = screen.getByRole("button", {
      name: `Inspect child ${childID}`,
    });
    fireEvent.click(opener);
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain("Automation not found");
    const { arm, path } = collapsePreviewBranches();
    fireEvent.click(screen.getByRole("button", { name: "Close preview" }));
    await waitFor(() => expect(document.activeElement).toBe(opener));
    expect(arm.getAttribute("aria-expanded")).toBe("true");
    expect(path.getAttribute("aria-expanded")).toBe("true");
    expectOriginalDefinition();
  });
});
