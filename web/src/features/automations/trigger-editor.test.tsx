import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  cleanup,
  fireEvent,
  render,
  screen,
  within,
} from "@testing-library/react";
import { createAgent } from "@ui-sdk/react/agent";
import { useMemo, useState } from "react";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { useBaseUrlVersion } from "../../api/client";
import type { Device, Entity } from "../../api/types";
import { Button } from "../../components/button";
import { HouseholdSettingsProvider } from "../household/household-settings";
import {
  editAutomationDocument,
  readAutomationDocument,
  sequenceDocument,
} from "./document";
import { flowSummaries } from "./flow/flow-summaries";
import { useFlowHistory } from "./flow/use-flow-history";
import { TriggerEditor } from "./trigger-editor";

const button = {
  id: "button",
  name: "Hall button",
  device_id: "hall",
  type: "hearth.enumevent/v1",
  support: { events: { names: ["single_press", "double_press"] } },
} as unknown as Entity;
const door = {
  id: "garage",
  name: "Garage door",
  device_id: "hall",
  type: "hearth.cover/v1",
  support: {},
} as Entity;

const fixtures = [
  button,
  door,
  {
    ...button,
    id: "desk",
    device_id: "desk",
    name: "Desk button",
    support: { events: { names: ["long_press"] } },
  },
  {
    ...door,
    id: "lamp",
    device_id: "desk",
    name: "Desk lamp",
    type: "hearth.power/v1",
  },
  {
    ...door,
    id: "temp",
    name: "Bedroom temperature",
    type: "hearth.temperature/v1",
  },
];
const noop = () => {};
const Household = ({ children }: { children: ReactNode }) => {
  const version = useBaseUrlVersion();
  const client = useMemo(() => {
    const cache = new QueryClient({
      defaultOptions: { queries: { enabled: false } },
    });
    cache.setQueryData(["core", version, "household"], {
      timezone: "Europe/Paris",
    });
    return cache;
  }, [version]);
  return (
    <QueryClientProvider client={client}>
      <HouseholdSettingsProvider>{children}</HouseholdSettingsProvider>
    </QueryClientProvider>
  );
};

const Harness = ({
  trigger,
  entities = fixtures,
  onCancel = noop,
  onAdd,
}: {
  trigger?: object | string;
  entities?: Entity[];
  onCancel?: () => void;
  onAdd?: (id: string, source: string) => boolean;
}) => {
  const words = flowSummaries({
    entities,
    devices: [
      { id: "desk", name: "Desk" },
      { id: "hall", name: "Hall" },
    ] as Device[],
    automations: [],
    destinations: [],
    automationsLoaded: true,
  });
  const source =
    typeof trigger === "string"
      ? trigger
      : JSON.stringify({ id: "start", ...trigger });
  const initial = readAutomationDocument(
    `{"name":"Lights","enabled":true,"triggers":[${trigger ? source : ""}],"steps":[{"id":"wait","kind":"delay","duration_ms":1}]}`
  );
  const { document, commit, undo, jumps } = useFlowHistory(initial, undefined);
  const [invalid, setInvalid] = useState<Record<string, string>>({});
  return (
    <>
      <TriggerEditor
        key={jumps}
        triggerId={trigger ? "start" : undefined}
        words={words}
        onCancel={onCancel}
        onAdd={
          onAdd ??
          ((_id, raw) =>
            commit((current) =>
              sequenceDocument(current, ["triggers"], (children) => [
                ...children,
                raw,
              ])
            ))
        }
        onRemove={vi.fn<() => void>()}
        ctx={{
          document,
          commit,
          resources: { entities },
          invalid,
          setInvalid: (key, value) =>
            setInvalid(value === null ? {} : { [key]: value }),
          apply: (path, raw) =>
            commit((current) => editAutomationDocument(current, path, raw)),
          sequence: (path, update) =>
            commit((current) => sequenceDocument(current, path, update)),
        }}
      />
      <Button
        onClick={() =>
          commit((current) =>
            readAutomationDocument(
              current.source.replace("30 17 * * *", "30 17 * * MON-FRI")
            )
          )
        }
      >
        Replace JSON
      </Button>
      <Button onClick={undo}>Undo</Button>
      <output data-testid="guard">
        {Object.keys(invalid).length ? "held" : "free"}
      </output>
      <output data-testid="source">{document.source}</output>
    </>
  );
};
const saved = () =>
  JSON.parse(screen.getByTestId("source").textContent ?? "").triggers[0];
const choose = async (label: string, name: string) => {
  fireEvent.keyDown(screen.getByRole("combobox", { name: label }), {
    key: "ArrowDown",
  });
  fireEvent.click(await screen.findByRole("option", { name }));
};

const pick = async (index: number, label: string, name: string) => {
  const stage = screen.getByRole("group", { name: `Stage ${index}` });
  fireEvent.keyDown(within(stage).getByRole("combobox", { name: label }), {
    key: "ArrowDown",
  });
  fireEvent.click(await screen.findByRole("option", { name }));
};
const durations = () => screen.getAllByLabelText("Duration");

describe(TriggerEditor, () => {
  afterEach(cleanup);

  it("adds a sequence with different Entities in displayed order", async () => {
    render(<Harness />);
    await choose("Trigger type", "Sequence");
    await pick(1, "Device", "Desk");
    await pick(1, "Entity", "Desk lamp");
    await pick(1, "Comparison", "Is");
    await pick(1, "Value", "On");
    fireEvent.click(screen.getByRole("button", { name: "Add stage" }));
    await pick(2, "Device", "Hall");
    await pick(2, "Entity", "Bedroom temperature");
    await pick(2, "Comparison", "Above");
    fireEvent.change(screen.getByLabelText("Value · °C"), {
      target: { value: "25" },
    });
    for (const field of screen.getAllByLabelText("Duration")) {
      fireEvent.change(field, { target: { value: "15" } });
    }
    fireEvent.click(screen.getAllByRole("button", { name: "Move up" })[1]);
    fireEvent.click(screen.getByRole("button", { name: "Add Trigger" }));
    expect(saved()).toMatchObject({
      kind: "sequence",
      stages: [
        { entity_id: "temp", comparisons: [{ operand: 25_000 }] },
        { entity_id: "lamp", comparisons: [{ operand: true }] },
      ],
    });
  });

  const rangeStage = {
    entity_id: "temp",
    for_seconds: 15,
    comparisons: [
      { value_pointer: "", operator: "gt", operand: 20_000 },
      { value_pointer: "", operator: "lt", operand: 25_000 },
    ],
  };

  it("retains both bounds when replacing a stage with a compatible Entity", async () => {
    render(
      <Harness
        entities={[
          ...fixtures,
          { ...fixtures[4], id: "outside", name: "Outside temperature" },
        ]}
        trigger={{ kind: "sequence", stages: [rangeStage] }}
      />
    );
    await choose("Entity", "Outside temperature");
    fireEvent.click(screen.getByRole("button", { name: "Replace" }));
    expect(saved().stages).toStrictEqual([
      { ...rangeStage, entity_id: "outside" },
    ]);
  });

  it("requires confirmation after losing a bound on an Entity round trip", async () => {
    render(<Harness trigger={{ kind: "sequence", stages: [rangeStage] }} />);
    await choose("Entity", "Garage door");
    await choose("Entity", "Bedroom temperature");
    await choose("Comparison", "Above");
    fireEvent.change(screen.getByLabelText("Value · °C"), {
      target: { value: "20" },
    });
    expect(saved().stages).toStrictEqual([rangeStage]);
    fireEvent.click(screen.getByRole("button", { name: "Replace" }));
    expect(saved().stages[0].comparisons).toStrictEqual([
      rangeStage.comparisons[0],
    ]);
  });

  it("keeps an incomplete stage and exact operands through moves", () => {
    render(
      <Harness
        trigger={`{"id":"start","kind":"sequence","stages":[
        {"entity_id":"temp","for_seconds":15,"comparisons":[{"value_pointer":"","operator":"gt","operand":25.00}]},
        {"entity_id":"lamp","for_seconds":10,"comparisons":[{"value_pointer":"","operator":"eq","operand":true}]}
      ]}`}
      />
    );
    fireEvent.change(durations()[0], { target: { value: "" } });
    fireEvent.click(screen.getAllByRole("button", { name: "Move down" })[0]);
    expect(screen.getByText(/^Stage 2: Enter a whole duration/u)).toBeTruthy();
    expect(durations()[1]).toHaveProperty("value", "");
    expect(saved().stages[0].entity_id).toBe("temp");
    fireEvent.change(durations()[1], { target: { value: "20" } });
    expect(saved().stages).toMatchObject([
      { entity_id: "lamp" },
      { entity_id: "temp", for_seconds: 20 },
    ]);
    expect(screen.getByTestId("source").textContent).toContain("25.00");
  });

  it("keeps focus on a saved stage when the Entity list refreshes", () => {
    const trigger = {
      kind: "sequence",
      stages: [
        {
          entity_id: "lamp",
          for_seconds: 15,
          comparisons: [{ value_pointer: "", operator: "eq", operand: true }],
        },
      ],
    };
    const { rerender } = render(<Harness trigger={trigger} />);
    screen.getByLabelText("Duration").focus();
    rerender(<Harness trigger={trigger} entities={[...fixtures]} />);
    expect(document.activeElement).toBe(screen.getByLabelText("Duration"));
  });

  it("drops the deadline when removing the second stage", () => {
    const stage = {
      entity_id: "lamp",
      for_seconds: 15,
      comparisons: [{ value_pointer: "", operator: "eq", operand: true }],
    };
    render(
      <Harness
        trigger={{
          kind: "sequence",
          stages: [stage, stage],
          within_seconds: 90,
        }}
      />
    );
    fireEvent.click(screen.getAllByRole("button", { name: "Remove stage" })[1]);
    expect(screen.queryByLabelText("Limit time to finish")).toBeNull();
    expect(saved().stages).toStrictEqual([stage]);
    expect(saved().within_seconds).toBeUndefined();
  });

  it("sets and clears the sequence timeout", () => {
    const stage = {
      entity_id: "lamp",
      for_seconds: 15,
      comparisons: [{ value_pointer: "", operator: "eq", operand: true }],
    };
    render(<Harness trigger={{ kind: "sequence", stages: [stage, stage] }} />);
    fireEvent.click(screen.getByLabelText("Limit time to finish"));
    fireEvent.change(durations()[2], { target: { value: "90" } });
    expect(saved().within_seconds).toBe(90);
    fireEvent.click(screen.getByLabelText("Limit time to finish"));
    expect(saved().within_seconds).toBeUndefined();
  });

  it("edits weekdays in household time and holds invalid custom schedules", async () => {
    render(<Harness trigger={{ kind: "cron", expression: "30 17 * * *" }} />);
    await choose("Schedule", "Weekdays");
    fireEvent.change(screen.getByLabelText("Time"), {
      target: { value: "08:05" },
    });
    expect(saved().expression).toBe("5 8 * * MON-FRI");
    await choose("Schedule", "Advanced");
    const exact = screen.getByLabelText("Exact cron");
    fireEvent.change(exact, { target: { value: "*/0 7 * * *" } });
    expect(exact.getAttribute("aria-invalid")).toBe("true");
    expect(saved().expression).toBe("5 8 * * MON-FRI");
    fireEvent.change(exact, { target: { value: "*/15 7 * * MON,WED" } });
    expect(saved().expression).toBe("*/15 7 * * MON,WED");
  });

  it("uses the replacement schedule on the same Trigger when editing its time", () => {
    render(<Harness trigger={{ kind: "cron", expression: "30 17 * * *" }} />);
    fireEvent.click(screen.getByRole("button", { name: "Replace JSON" }));
    expect(screen.getByRole("combobox", { name: "Schedule" }).textContent).toBe(
      "Weekdays"
    );
    fireEvent.change(screen.getByLabelText("Time"), {
      target: { value: "08:15" },
    });
    expect(saved().expression).toBe("15 8 * * MON-FRI");
  });

  it("preserves a custom day's time when choosing weekdays and restores the exact schedule on Undo", async () => {
    render(<Harness trigger={{ kind: "cron", expression: "30 17 * * MON" }} />);
    await choose("Schedule", "Weekdays");
    expect(saved().expression).toBe("30 17 * * MON-FRI");
    expect(screen.getByLabelText("Time")).toHaveProperty("value", "17:30");
    fireEvent.click(screen.getByRole("button", { name: "Undo" }));
    expect(saved().expression).toBe("30 17 * * MON");
    expect(
      screen
        .getByRole("checkbox", { name: "Monday" })
        .getAttribute("aria-checked")
    ).toBe("true");
  });

  it("restores a multi-time schedule on Cancel", async () => {
    const expression = "0 8,17 * * MON";
    render(<Harness trigger={{ kind: "cron", expression }} />);
    await choose("Schedule", "Weekends");
    expect(screen.getByLabelText("Time")).toHaveProperty("value", "");

    expect(saved().expression).toBe(expression);
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(screen.getByLabelText("Exact cron")).toHaveProperty(
      "value",
      expression
    );
  });

  it("replaces a multi-time schedule in one undoable edit", async () => {
    const expression = "0 8,17 * * MON";
    render(<Harness trigger={{ kind: "cron", expression }} />);
    await choose("Schedule", "Weekdays");
    fireEvent.change(screen.getByLabelText("Time"), {
      target: { value: "09:15" },
    });
    expect(saved().expression).toBe(expression);
    fireEvent.click(screen.getByRole("button", { name: "Replace" }));
    expect(saved().expression).toBe("15 9 * * MON-FRI");
    fireEvent.click(screen.getByRole("button", { name: "Undo" }));
    expect(saved().expression).toBe(expression);
  });

  it("keeps typing in Custom across a temporarily simple cron expression", () => {
    render(
      <Harness trigger={{ kind: "cron", expression: "30 17 * * MON-FRI/2" }} />
    );
    const input = screen.getByLabelText("Exact cron");
    let text = "";
    for (const character of "0 8 * * */2") {
      text += character;
      fireEvent.change(input, { target: { value: text } });
      expect(screen.getByLabelText("Exact cron")).toHaveProperty("value", text);
    }
    expect(saved().expression).toBe("0 8 * * */2");
  });

  it("keeps the original weekday spelling when opening the exact editor", async () => {
    const expression = "00 07 * * 4,1";
    render(<Harness trigger={{ kind: "cron", expression }} />);
    await choose("Schedule", "Advanced");
    expect(screen.getByLabelText("Exact cron")).toHaveProperty(
      "value",
      expression
    );
    expect(saved().expression).toBe(expression);
  });

  it("shows only the Trigger type picker before selection", () => {
    render(<Harness />);
    expect(
      screen.getByRole("combobox", { name: "Trigger type" }).textContent
    ).toBe("Choose…");
    expect(screen.queryByRole("definition")).toBeNull();
    expect(screen.queryByText("Choose a Trigger.")).toBeNull();
    expect(screen.queryByRole("button", { name: "Add Trigger" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Cancel" })).toBeNull();
  });

  it("does not preselect a sole channel or event", async () => {
    render(<Harness />);
    const agent = createAgent();
    expect(agent.snapshot()).toStrictEqual(
      expect.arrayContaining([
        expect.objectContaining({
          component: "select",
          label: "Trigger type",
          value: "",
        }),
      ])
    );
    await choose("Trigger type", "Device event");
    await choose("Device", "Desk");
    expect(screen.queryByRole("combobox", { name: "Event" })).toBeNull();
    await choose("Entity", "Desk button");
    const submit = screen.getByRole("button", { name: "Add Trigger" });
    expect(submit).toHaveProperty("disabled", true);
    await choose("Event", "Long press");
    fireEvent.click(submit);
    expect(saved()).toMatchObject({
      entity_id: "desk",
      event_name: "long_press",
    });
  });

  it("uses supported button event names", async () => {
    render(
      <Harness
        trigger={{
          kind: "entity_event",
          entity_id: "button",
          event_name: "single_press",
        }}
      />
    );
    await choose("Event", "Double press");
    expect(saved().event_name).toBe("double_press");
  });

  it("keeps Add disabled until a day is selected and cancels without inserting", async () => {
    const cancel = vi.fn<() => void>();
    render(<Harness onCancel={cancel} />, { wrapper: Household });
    await choose("Trigger type", "Schedule");
    const submit = screen.getByRole("button", { name: "Add Trigger" });
    expect(submit).toHaveProperty("disabled", true);
    await choose("Schedule", "Selected days");
    fireEvent.change(screen.getByLabelText("Time"), {
      target: { value: "07:15" },
    });
    expect(submit).toHaveProperty("disabled", true);
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(cancel).toHaveBeenCalledOnce();
    expect(saved()).toBeUndefined();
  });

  it("blocks a complete schedule without an explicit household zone", async () => {
    render(<Harness />);
    await choose("Trigger type", "Schedule");
    fireEvent.change(screen.getByLabelText("Time"), {
      target: { value: "07:15" },
    });
    const submit = screen.getByRole("button", { name: "Add Trigger" });
    expect(submit).toHaveProperty("disabled", true);
    fireEvent.click(submit);
    expect(saved()).toBeUndefined();
  });

  it("previews before insertion and retains the draft after a refused Add", async () => {
    const add = vi.fn<(id: string, source: string) => boolean>(() => false);
    render(<Harness onAdd={add} />, { wrapper: Household });
    await choose("Trigger type", "Schedule");
    const submit = screen.getByRole("button", { name: "Add Trigger" });
    await choose("Schedule", "Selected days");
    fireEvent.change(screen.getByLabelText("Time"), {
      target: { value: "07:15" },
    });
    for (const name of ["Monday", "Thursday"]) {
      fireEvent.click(screen.getByRole("checkbox", { name }));
    }
    expect(
      screen.getByText(/When it's 7:15 AM on Monday and Thursday/u)
    ).toBeTruthy();
    expect(add).not.toHaveBeenCalled();
    fireEvent.click(submit);
    expect(JSON.parse(add.mock.calls[0][1]).expression).toBe(
      "15 7 * * MON,THU"
    );
    expect(screen.getByLabelText("Time")).toHaveProperty("value", "07:15");
    expect(saved()).toBeUndefined();
  });

  it("requires an explicit event and checks refreshed support before Add", async () => {
    const { rerender } = render(<Harness />);
    await choose("Trigger type", "Device event");
    await choose("Device", "Hall");
    await choose("Entity", "Hall button");
    const submit = screen.getByRole("button", { name: "Add Trigger" });
    expect(submit).toHaveProperty("disabled", true);
    await choose("Event", "Double press");
    expect(screen.getByText("When Hall sends “Double press”.")).toBeTruthy();
    for (const [names, message] of [
      [[], /provides no events/u],
      [["Bad name"], /missing or malformed/u],
      [["other"], /is unavailable/u],
    ] as const) {
      rerender(
        <Harness entities={[{ ...button, support: { events: { names } } }]} />
      );
      expect(submit).toHaveProperty("disabled", true);
      expect(screen.getByText(message)).toBeTruthy();
    }
  });

  it("requires confirmation before replacing an incompatible event", async () => {
    render(
      <Harness
        trigger={{
          kind: "entity_event",
          entity_id: "button",
          event_name: "double_press",
        }}
      />
    );
    await choose("Device", "Desk");
    await choose("Entity", "Desk button");
    expect(screen.getByText(/is unavailable/u)).toBeTruthy();
    await choose("Event", "Long press");
    expect({
      entity: saved().entity_id,
      guard: screen.getByTestId("guard").textContent,
    }).toStrictEqual({ entity: "button", guard: "held" });
    fireEvent.click(screen.getByRole("button", { name: "Replace" }));
    expect(saved()).toMatchObject({
      entity_id: "desk",
      event_name: "long_press",
    });
    expect(screen.getByTestId("guard").textContent).toBe("free");
    fireEvent.click(screen.getByRole("button", { name: "Undo" }));
    expect(saved().event_name).toBe("double_press");
  });

  it("uses an exact threshold and drops the preview for unfinished text", async () => {
    const { rerender } = render(<Harness />);
    await choose("Trigger type", "Device reading");
    await choose("Device", "Hall");
    await choose("Entity", "Bedroom temperature");
    await choose("Start when", "Rises above");
    const value = screen.getByLabelText("Value · °C");
    fireEvent.change(value, { target: { value: "25" } });
    expect(
      screen.getByText("When Bedroom temperature rises above 25 °C.")
    ).toBeTruthy();
    fireEvent.change(value, { target: { value: "25." } });
    expect(screen.queryByText(/rises above 25/u)).toBeNull();
    rerender(<Harness entities={[]} />);
    rerender(<Harness />);
    const restored = screen.getByLabelText("Value · °C");
    expect(restored).toHaveProperty("value", "25.");
    expect(screen.getByRole("button", { name: "Add Trigger" })).toHaveProperty(
      "disabled",
      true
    );
    fireEvent.change(restored, { target: { value: "25.1" } });
    fireEvent.click(screen.getByRole("button", { name: "Add Trigger" }));
    expect(saved()).toMatchObject({
      dispositions: ["applied"],
      comparisons: [{ value_pointer: "", operator: "gt", operand: 25_100 }],
      previous_comparisons: [
        { value_pointer: "", operator: "lte", operand: 25_100 },
      ],
    });
  });

  it("requires an explicit hold and converts only exact units", async () => {
    render(<Harness />);
    await choose("Trigger type", "Sequence");
    await choose("Device", "Desk");
    await choose("Entity", "Desk lamp");
    await choose("Comparison", "Is");
    await choose("Value", "On");
    const submit = screen.getByRole("button", { name: "Add Trigger" });
    expect(submit).toHaveProperty("disabled", true);
    await choose("Unit", "Minutes");
    fireEvent.change(screen.getByLabelText("Duration"), {
      target: { value: "5" },
    });
    expect(
      screen.getByText("When Desk lamp stays on for 5 minutes.")
    ).toBeTruthy();
    await choose("Unit", "Seconds");
    expect(screen.getByLabelText("Duration")).toHaveProperty("value", "300");
    fireEvent.click(submit);
    expect(saved().stages[0]).toStrictEqual({
      entity_id: "lamp",
      for_seconds: 300,
      comparisons: [{ value_pointer: "", operator: "eq", operand: true }],
    });
  });

  it("holds an invalid edit until canceled and keeps the saved duration", () => {
    render(
      <Harness
        trigger={{
          kind: "sequence",
          stages: [
            {
              entity_id: "lamp",
              for_seconds: 61,
              comparisons: [
                { value_pointer: "", operator: "eq", operand: true },
              ],
            },
          ],
        }}
      />
    );
    const duration = screen.getByLabelText("Duration");
    expect(duration).toHaveProperty("value", "61");
    fireEvent.change(duration, { target: { value: "1.5" } });
    expect(saved().stages[0].for_seconds).toBe(61);
    expect(screen.getByTestId("guard").textContent).toBe("held");
    fireEvent.click(screen.getByRole("button", { name: "Reset" }));
    expect(screen.getByTestId("guard").textContent).toBe("free");
    expect(screen.getByLabelText("Duration")).toHaveProperty("value", "61");
  });

  it("changes only the Advanced operator, preserving escaped pointer and value tokens", async () => {
    const trigger = String.raw`{"id":"start","kind":"observation","entity_id":"garage","dispositions":["applied"],"comparisons":[{"value_pointer":"\/mot\u0069on","operator":"eq","operand":"op\u0065ning"}]}`;
    render(<Harness trigger={trigger} />);
    await choose("Comparison", "Is not");
    fireEvent.click(screen.getByRole("button", { name: "Replace" }));
    expect(screen.getByTestId("source").textContent).toContain(
      trigger.replace('"eq"', '"ne"')
    );
  });

  it("keeps a partial Advanced number through refresh until its field changes", async () => {
    const trigger = {
      kind: "observation",
      entity_id: "garage",
      dispositions: ["applied"],
      comparisons: [
        { value_pointer: "/position", operator: "gt", operand: 50 },
      ],
    };
    const { rerender } = render(<Harness trigger={trigger} />);
    fireEvent.change(screen.getByLabelText("Value · %"), {
      target: { value: "25." },
    });
    rerender(<Harness trigger={trigger} entities={[]} />);
    rerender(<Harness trigger={trigger} />);
    const restored = screen.getByLabelText("Value · %");
    expect(restored).toHaveProperty("value", "25.");
    expect(restored.getAttribute("aria-invalid")).toBe("true");
    expect(screen.getByRole("button", { name: "Replace" })).toHaveProperty(
      "disabled",
      true
    );
    expect(saved()).toMatchObject(trigger);
    await choose("Reading", "Motion");
    await choose("Reading", "Position");
    expect(screen.getByLabelText("Value · %")).toHaveProperty("value", "");
  });

  it("keeps pending Advanced comparisons through a metadata refresh", async () => {
    const trigger = {
      kind: "observation",
      entity_id: "garage",
      dispositions: ["applied"],
      comparisons: [
        { value_pointer: "/motion", operator: "eq", operand: "opening" },
      ],
    };
    const { rerender } = render(<Harness trigger={trigger} />);
    await choose("Comparison", "Is not");
    rerender(<Harness trigger={trigger} entities={[]} />);
    expect(screen.queryByRole("combobox", { name: "Comparison" })).toBeNull();
    rerender(<Harness trigger={trigger} />);
    expect(
      screen.getByRole("combobox", { name: "Comparison" }).textContent
    ).toBe("Is not");
    fireEvent.click(
      screen.getByRole("checkbox", { name: "Whole State stays the same" })
    );
    fireEvent.click(screen.getByRole("button", { name: "Replace" }));
    expect(saved()).toMatchObject({
      dispositions: ["applied", "unchanged"],
      comparisons: [{ operator: "ne" }],
    });
  });

  it("adds a typed previous comparison without rewriting an opaque current one", async () => {
    const comparison = {
      value_pointer: "/motion",
      operator: "eq",
      operand: null,
    };
    render(
      <Harness
        trigger={{
          kind: "observation",
          entity_id: "garage",
          dispositions: ["applied"],
          comparisons: [comparison],
        }}
      />
    );
    fireEvent.click(
      screen.getByRole("checkbox", { name: "Whole State stays the same" })
    );
    fireEvent.click(
      screen.getAllByRole("button", { name: "Add comparison" })[1]
    );
    expect(screen.getByRole("button", { name: "Replace" })).toHaveProperty(
      "disabled",
      true
    );
    await choose("Reading", "Motion");
    await choose("Comparison", "Is");
    await choose("Value", "Opening");
    fireEvent.click(screen.getByRole("button", { name: "Replace" }));
    expect(saved()).toMatchObject({
      dispositions: ["applied", "unchanged"],
      comparisons: [comparison],
      previous_comparisons: [
        { value_pointer: "/motion", operator: "eq", operand: "opening" },
      ],
    });
  });
});
