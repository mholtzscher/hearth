import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import type { Entity } from "../../api/types";
import { Button } from "../../components/button";
import {
  editAutomationDocument,
  readAutomationDocument,
  sequenceDocument,
} from "./document";
import { useFlowHistory } from "./flow/use-flow-history";
import { TriggerEditor } from "./trigger-editor";

const button = {
  id: "button",
  name: "Button",
  type: "hearth.enumevent/v1",
  support: { events: { names: ["single_press", "double_press"] } },
} as unknown as Entity;
const door = {
  id: "garage",
  name: "Garage door",
  type: "hearth.cover/v1",
  support: {},
} as Entity;

const Harness = ({ trigger }: { trigger: object }) => {
  const initial = readAutomationDocument(
    JSON.stringify({
      name: "Lights",
      enabled: true,
      triggers: [{ id: "start", ...trigger }],
      steps: [{ id: "wait", kind: "delay", duration_ms: 1 }],
    })
  );
  const { document, commit, undo, jumps } = useFlowHistory(initial, undefined);
  const [invalid, setInvalid] = useState<Record<string, string>>({});
  return (
    <>
      <TriggerEditor
        key={jumps}
        triggerId="start"
        onAdd={vi.fn<() => void>()}
        onRemove={vi.fn<() => void>()}
        ctx={{
          document,
          commit,
          resources: { entities: [button, door] },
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

describe(TriggerEditor, () => {
  afterEach(cleanup);

  it("edits weekdays in household time and holds invalid custom schedules", async () => {
    render(<Harness trigger={{ kind: "cron", expression: "30 17 * * *" }} />);
    await choose("Schedule", "Weekdays");
    fireEvent.change(screen.getByLabelText("Time"), {
      target: { value: "08:05" },
    });
    expect(saved().expression).toBe("5 8 * * MON-FRI");
    await choose("Schedule", "Custom");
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
    expect(screen.getByLabelText("Exact cron")).toHaveProperty(
      "value",
      "30 17 * * MON"
    );
  });

  it("waits for an explicit time before replacing a multi-time schedule in one edit", async () => {
    const expression = "0 8,17 * * MON";
    render(<Harness trigger={{ kind: "cron", expression }} />);
    await choose("Schedule", "Weekends");
    expect(screen.getByLabelText("Time")).toHaveProperty("value", "");

    expect(saved().expression).toBe(expression);
    fireEvent.click(screen.getByRole("button", { name: "Reset" }));
    expect(screen.getByLabelText("Exact cron")).toHaveProperty(
      "value",
      expression
    );
    await choose("Schedule", "Weekdays");
    fireEvent.change(screen.getByLabelText("Time"), {
      target: { value: "09:15" },
    });
    expect(saved().expression).toBe("15 9 * * MON-FRI");
    fireEvent.click(screen.getByRole("button", { name: "Undo" }));
    expect(saved().expression).toBe(expression);
  });

  it("keeps typing in Custom across a temporarily simple cron expression", () => {
    render(<Harness trigger={{ kind: "cron", expression: "30 17 * * MON" }} />);
    const input = screen.getByLabelText("Exact cron");
    let text = "";
    for (const character of "0 8 * * */2") {
      text += character;
      fireEvent.change(input, { target: { value: text } });
      expect(screen.getByLabelText("Exact cron")).toHaveProperty("value", text);
    }
    expect(saved().expression).toBe("0 8 * * */2");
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

  it("adds a typed previous comparison without replacing the current reading", () => {
    const comparison = {
      value_pointer: "/motion",
      operator: "eq",
      operand: "opening",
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
      screen.getByRole("checkbox", { name: "The reading stays the same" })
    );
    fireEvent.click(
      screen.getAllByRole("button", { name: "Add comparison" })[1]
    );
    expect(saved()).toMatchObject({
      dispositions: ["applied", "unchanged"],
      comparisons: [comparison],
      previous_comparisons: [
        { value_pointer: "/position", operator: "eq", operand: 0 },
      ],
    });
  });
});
