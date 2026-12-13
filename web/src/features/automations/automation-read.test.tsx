import { QueryClientProvider } from "@tanstack/react-query";
import {
  act,
  cleanup,
  fireEvent,
  render as baseRender,
  renderHook,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import type { ReactElement, ReactNode } from "react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";

import { createHearthQueryClient } from "../../api/query-client";
import { HearthQueryProvider } from "../../api/query-provider";
import { automationFixture } from "../../pages/automation-fetch-fake";
import { AutomationCard } from "./automation-card";
import { AutomationLibrary } from "./automation-library";
import { useAutomationReferences } from "./automation-references";
import { readAutomationDocument } from "./document";
import { useFlowFacts } from "./flow/flow-facts";

const render = (ui: ReactElement) =>
  baseRender(<MemoryRouter>{ui}</MemoryRouter>, {
    wrapper: HearthQueryProvider,
  });

const child = "aut_01920000-0000-7000-8000-00000000000b";
const destination = "ndst_01920000-0000-7000-8000-00000000000a";
const fingerprint = `sha256-v1:${"a".repeat(64)}`;
const definition = `{"name":"Parent","enabled":true,"triggers":[{"id":"motion","kind":"observation","entity_id":"ent_a","dispositions":["applied"],"comparisons":[{"value_pointer":"/level","operator":"lt","operand":9007199254740993}],"previous_comparisons":[{"value_pointer":"/level","operator":"gt","operand":1e-999}]}],"conditions":{"id":"state","kind":"entity_state","entity_id":"ent_a","value_pointer":"/level","operator":"eq","operand":123.456789012345678901},"variables":{"large":9007199254740993},"variables_expr":{"next":"trigger.kind"},"steps":[{"id":"if","kind":"if","conditions":{"id":"check","kind":"expression","expr":"true"},"then":[{"id":"call","kind":"sub_automation","automation_id":"${child}"},{"id":"command","kind":"command","entity_id":"ent_a","operation":"set","parameters":{"level":9007199254740993}}],"else":[{"id":"notification","kind":"notification","destination_id":"${destination}","title":"Notice","message_expr":"vars.next"}]},{"id":"wait","kind":"delay","duration_ms":120000},{"id":"fn","kind":"function","adapter_id":"adapter","function_key":"inspect","contract_fingerprint":"${fingerprint}","arguments":{"n":1e-999}},{"id":"read","kind":"read_state","entity_id":"ent_a","value_pointer":"/level","max_age_seconds":20,"on_unusable":"null"},{"id":"set","kind":"set_variables","assignments":{"n":9007199254740993},"assignments_expr":{"x":"vars.next"}}]}`;
const childDefinition =
  '{"name":"Entry lights","enabled":false,"triggers":[],"steps":[{"id":"wait","kind":"delay","duration_ms":1000}]}';
const response = (raw: string, status = 200) =>
  new Response(raw, {
    status,
    headers: { "content-type": "application/json" },
  });
const setup = (
  childResponse: () => Response | Promise<Response> = () =>
    response(`{"id":"${child}","revision":1,"definition":${childDefinition}}`),
  names = true
) => {
  vi.stubGlobal(
    "fetch",
    vi.fn<(input: RequestInfo | URL) => Response | Promise<Response>>(
      (input) => {
        const url = String(input);
        if (url.includes(`/automations/${child}`)) {
          return childResponse();
        }
        if (
          !names &&
          (url.startsWith("/v1/entities") || url.startsWith("/v1/devices"))
        ) {
          return response('{"title":"Unavailable"}', 503);
        }
        if (url.startsWith("/v1/entities")) {
          return response(
            '{"items":[{"id":"ent_a","device_id":"dev_a","name":"Hall sensor","type":"temperature","support":{}}]}'
          );
        }
        if (url.startsWith("/v1/devices")) {
          return response(
            '{"items":[{"id":"dev_a","name":"Hallway multisensor"}]}'
          );
        }
        if (url.startsWith("/v1/notification-destinations")) {
          return response(
            `{"items":[{"id":"${destination}","name":"My phone","available":true}]}`
          );
        }
        return response('{"items":[]}');
      }
    )
  );
};
describe("Automation read views", () => {
  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
  });

  it("shares concurrent card and canvas reads and keeps settled facts stable", async () => {
    setup();
    const document = readAutomationDocument(definition);
    const { result, rerender } = renderHook(
      () => ({
        card: useAutomationReferences(document),
        facts: useFlowFacts(),
      }),
      { wrapper: HearthQueryProvider }
    );
    await waitFor(() => {
      expect(result.current.card.entityLabel("ent_a")).toBe(
        "Hall sensor (Hallway multisensor)"
      );
      expect(result.current.card.destinationName(destination)).toBe("My phone");
      expect(result.current.facts.automationsLoaded).toBeTruthy();
      expect(result.current.facts.destinations[0]?.name).toBe("My phone");
      expect(result.current.facts.devices[0]?.name).toBe("Hallway multisensor");
    });
    const { facts, card } = result.current;
    expect(card.entity("ent_a")).toBe(facts.entities[0]);
    rerender();
    expect(result.current.facts).toBe(facts);
    expect(fetch).toHaveBeenCalledTimes(5);
  });

  it("names newer Automations on the canvas while the library rejects unknown Steps", async () => {
    const automation = automationFixture();
    Object.assign(automation.definition, {
      steps: [{ id: "future", kind: "teleport" }],
    });
    const requests = vi.fn<(url: string) => Response>((url) => {
      const items = url.includes("/automations") ? [automation] : [];
      return Response.json({ items });
    });
    vi.stubGlobal("fetch", requests);
    const { result } = renderHook(useFlowFacts, {
      wrapper: ({ children }) => (
        <HearthQueryProvider>
          <MemoryRouter>
            <AutomationLibrary />
            {children}
          </MemoryRouter>
        </HearthQueryProvider>
      ),
    });
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain("Couldn't load your Automations.");
    await waitFor(() => expect(result.current.automationsLoaded).toBeTruthy());
    expect(result.current.automations).toStrictEqual([
      { id: automation.id, name: automation.definition.name },
    ]);
    expect(requests).toHaveBeenCalledTimes(4);
  });

  it("retries failed picker reads on a new mount and drops stale choices after a failed refresh", async () => {
    const client = createHearthQueryClient();
    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    );
    vi.stubGlobal("fetch", () => new Response(null, { status: 503 }));
    const first = renderHook(useFlowFacts, { wrapper });
    await waitFor(() => {
      const failed = client.getQueryCache().findAll({
        predicate: (query) => query.state.status === "error",
      });
      expect(failed).toHaveLength(4);
    });
    const empty = first.result.current;
    setup();
    const second = renderHook(useFlowFacts, { wrapper });
    await waitFor(() => {
      expect(second.result.current.entities[0]?.id).toBe("ent_a");
      expect(second.result.current.devices[0]?.id).toBe("dev_a");
      expect(second.result.current.destinations[0]?.id).toBe(destination);
      expect(second.result.current.automationsLoaded).toBeTruthy();
      expect(first.result.current).toStrictEqual(second.result.current);
    });
    vi.stubGlobal("fetch", (url: string) =>
      url.includes("/automations")
        ? Response.json({ items: [{ id: child, definition: { name: null } }] })
        : new Response(null, { status: 503 })
    );
    await act(() => client.refetchQueries());
    await waitFor(() => expect(second.result.current).toStrictEqual(empty));
  });

  it("loads repeated nested children once in order and distinguishes temporary failures", async () => {
    const other = child.replace(/b$/u, "c");
    const source = definition.replace(
      '"else":[',
      `"else":[
      {"id":"second","kind":"sub_automation","automation_id":"${other}"},
      {"id":"again","kind":"sub_automation","automation_id":"${child}"},`
    );
    const temporary = Promise.withResolvers<Response>();
    const requests: string[] = [];
    vi.stubGlobal("fetch", (url: string) => {
      requests.push(url);
      if (url.endsWith(child)) {
        return temporary.promise;
      }
      return new Response(null, { status: 404 });
    });
    const { result } = renderHook(
      () => useAutomationReferences(readAutomationDocument(source)),
      {
        wrapper: HearthQueryProvider,
      }
    );
    await waitFor(() =>
      expect(result.current.childMissing(other)).toBeTruthy()
    );
    await act(async () => {
      temporary.resolve(new Response(null, { status: 503 }));
      await temporary.promise;
    });
    expect(result.current.childMissing(child)).toBeFalsy();
    expect(result.current.childName(child)).toBeUndefined();
    expect(
      requests.filter((url) => url.startsWith("/v1/automations/"))
    ).toStrictEqual([`/v1/automations/${child}`, `/v1/automations/${other}`]);
  });

  it("does not present a structurally invalid document as supported", () => {
    setup();
    const invalid = {
      ...readAutomationDocument(definition),
      source: definition.replace('"id":"wait"', '"id":"if"'),
    };
    render(<AutomationCard document={invalid} />);
    expect(screen.getByRole("alert").textContent).toContain(
      "Step IDs must be unique"
    );
    expect(screen.queryByLabelText("Sentence sequence")).toBeNull();
  });

  it("shows complete exact values in distinct prose", async () => {
    setup();
    render(<AutomationCard document={readAutomationDocument(definition)} />);
    const inspect = await screen.findByRole("button", {
      name: "Inspect child Entry lights",
    });
    expect(inspect.textContent).toBe("Inspect child");
    const [sentence] = screen.getAllByLabelText("Sentence sequence");
    expect(sentence.tagName).toBe("DIV");
    const article = screen.getByRole("article");
    for (const text of [
      "Hall sensor (Hallway multisensor)",
      "9007199254740993",
      "1e-999",
      "123.456789012345678901",
      "My phone",
      "Notice",
      "vars.next",
      "Wait 2 minutes",
      "adapter / inspect",
      "on unusable: null",
      "Set variables:",
    ]) {
      expect(article.textContent).toContain(text);
    }
  });

  it("shows numbered nested stack views with exact code values", async () => {
    setup();
    render(<AutomationCard document={readAutomationDocument(definition)} />);
    await screen.findByRole("button", { name: "Inspect child Entry lights" });
    fireEvent.click(screen.getByRole("radio", { name: "Steps" }));
    const [stack] = screen.getAllByLabelText("Step stack sequence");
    expect(stack.tagName).toBe("OL");
    expect(
      within(stack).getByText("Then · true", { exact: false })
    ).toBeTruthy();
    expect(stack.textContent).toContain('"level":9007199254740993');
    for (const id of ["ent_a", child, destination, fingerprint]) {
      expect(stack.textContent).not.toContain(id);
    }
  });

  it("links referenced entities and keeps expressions intact in the step stack", async () => {
    setup();
    render(<AutomationCard document={readAutomationDocument(definition)} />);
    await screen.findByRole("button", { name: "Inspect child Entry lights" });
    fireEvent.click(screen.getByRole("radio", { name: "Steps" }));
    const [stack] = screen.getAllByLabelText("Step stack sequence");
    const [entityLink] = within(stack).getAllByRole("link", {
      name: "Hall sensor (Hallway multisensor)",
    });
    expect(entityLink.getAttribute("href")).toBe("/entities/ent_a");
    expect(entityLink.getAttribute("title")).toBe("ent_a");
    const numbers = [
      ...stack.querySelectorAll('[data-slot="automation-code"] .token.number'),
    ].map((token) => token.textContent);
    expect(numbers).toContain("9007199254740993");
    expect(
      [...stack.querySelectorAll('[data-slot="automation-code"]')].map(
        (code) => code.textContent
      )
    ).toContain("vars.next");
    expect(stack.textContent).not.toContain("expression vars.next");
  });

  it("returns from the step stack to the sentence sequence with exact values", async () => {
    setup();
    render(<AutomationCard document={readAutomationDocument(definition)} />);
    await screen.findByRole("button", { name: "Inspect child Entry lights" });
    fireEvent.click(screen.getByRole("radio", { name: "Steps" }));
    fireEvent.click(screen.getByRole("radio", { name: "Sentence" }));
    expect(
      screen.getAllByLabelText("Sentence sequence")[0].textContent
    ).toContain('"level":9007199254740993');
  });

  it("shows loading and the current read-only child with navigation", async () => {
    let resolvePreview!: (value: Response) => void;
    let calls = 0;
    setup(() => {
      calls += 1;
      if (calls === 1) {
        return Promise.resolve(
          response(
            `{"id":"${child}","revision":1,"definition":${childDefinition}}`
          )
        );
      }
      const deferred = Promise.withResolvers<Response>();
      resolvePreview = deferred.resolve;
      return deferred.promise;
    });
    render(<AutomationCard document={readAutomationDocument(definition)} />);
    fireEvent.click(
      await screen.findByRole("button", { name: "Inspect child Entry lights" })
    );
    expect(screen.getByRole("status").textContent).toContain("Loading");
    resolvePreview(
      response(
        `{"id":"${child}","revision":2,"definition":${childDefinition.replace("Entry lights", "Current child")}}`
      )
    );
    await expect(
      screen.findByRole("heading", { name: "Current child" })
    ).resolves.toBeTruthy();
    expect(
      screen
        .getByRole("link", { name: "Open Automation and history" })
        .getAttribute("href")
    ).toBe(`/automations/${child}`);
  });

  it("distinguishes a failed child request and ignores a late response after close", async () => {
    let resolvePreview!: (value: Response) => void;
    let calls = 0;
    setup(() => {
      calls += 1;
      if (calls === 1) {
        return Promise.resolve(
          response(
            `{"id":"${child}","revision":1,"definition":${childDefinition}}`
          )
        );
      }
      if (calls === 2) {
        return Promise.resolve(response('{"title":"Unavailable"}', 503));
      }
      const deferred = Promise.withResolvers<Response>();
      resolvePreview = deferred.resolve;
      return deferred.promise;
    });
    render(<AutomationCard document={readAutomationDocument(definition)} />);
    const button = await screen.findByRole("button", {
      name: "Inspect child Entry lights",
    });
    fireEvent.click(button);
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain("Could not load Automation");
    fireEvent.click(screen.getByRole("button", { name: "Close preview" }));
    fireEvent.click(button);
    expect(screen.getByRole("status")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Close preview" }));
    resolvePreview(
      response(`{"id":"${child}","revision":1,"definition":${childDefinition}}`)
    );
    await waitFor(() =>
      expect(screen.queryByLabelText("Referenced Automation")).toBeNull()
    );
  });

  it("labels references by ID when names are unavailable and says when a child is missing", async () => {
    setup(() => response('{"title":"Not Found"}', 404), false);
    render(
      <AutomationCard
        document={readAutomationDocument(definition)}
        automationId="aut_parent"
      />
    );
    await expect(
      screen.findByText("Automation not found. It may have been removed.")
    ).resolves.toBeTruthy();
    expect(
      screen.getAllByRole("link", { name: "ent_a" })[0].getAttribute("href")
    ).toBe("/entities/ent_a");
    expect(
      screen.getByRole("button", { name: `Inspect child ${child}` })
    ).toBeTruthy();
    expect(
      screen.getByRole("article").querySelector("header")?.textContent
    ).not.toContain("aut_parent");
  });
});
