import {
  cleanup,
  fireEvent,
  render,
  screen,
  within,
} from "@testing-library/react";
import { useMemo, useState } from "react";
import { afterEach, describe, expect, it } from "vitest";

import type { Entity } from "../../api/types";
import { Condition } from "./condition-editor";
import type { Context } from "./condition-editor";
import {
  editAutomationDocument,
  readAutomationDocument,
  sequenceDocument,
} from "./document";
import { useFlowHistory } from "./flow/use-flow-history";

const light = {
  id: "ent_light",
  name: "Light",
  type: "hearth.brightness/v1",
  support: { operations: { set: {} } },
} as unknown as Entity;

/** The Condition editor on a document's Only if, as the flow's panel hosts it. */
const Harness = ({ source }: { source: string }) => {
  const initial = useMemo(() => readAutomationDocument(source), [source]);
  const { document, commit } = useFlowHistory(initial, undefined);
  const [invalidFields, setInvalidFields] = useState<Record<string, string>>(
    {}
  );
  const ctx: Context = {
    document,
    resources: {
      entities: [
        light,
        { ...light, id: "ent_desk", name: "Desk" },
        {
          ...light,
          id: "ent_sensor",
          name: "Illuminance",
          type: "hearth.numericsensor/v1",
          support: { state: { unit: "lx" } },
        },
      ],
    },
    commit,
    apply: (path, raw) =>
      commit((current) => editAutomationDocument(current, path, raw)),
    sequence: (path, update) =>
      commit((current) => sequenceDocument(current, path, update)),
    invalid: invalidFields,
    setInvalid: (key, value) =>
      setInvalidFields((previous) =>
        value === null
          ? Object.fromEntries(
              Object.entries(previous).filter(([field]) => field !== key)
            )
          : { ...previous, [key]: value }
      ),
  };
  const [first] = document.definition.steps;
  const branch = first?.kind === "if";
  const conditions = branch ? first.conditions : document.definition.conditions;
  return (
    <>
      {conditions && (
        <section aria-label="Only if">
          <Condition
            ctx={ctx}
            value={conditions}
            path={branch ? ["steps", 0, "conditions"] : ["conditions"]}
            reached={branch}
          />
        </section>
      )}
      <output data-testid="source">{document.source}</output>
    </>
  );
};

const source = () => screen.getByTestId("source").textContent ?? "";
const definition = (operand: string) =>
  `{"name":"Age","enabled":false,"triggers":[],"conditions":{"id":"state","kind":"entity_state","entity_id":"ent_light","value_pointer":"","operator":"eq","operand":${operand}},"steps":[{"id":"wait","kind":"delay","duration_ms":1}]}`;

describe("Condition editor", () => {
  afterEach(cleanup);

  it("edits nested calendar filters and keeps invalid bounds out of the document", () => {
    render(
      <Harness
        source={`{
          "name":"Night","enabled":false,"triggers":[],
          "conditions":{"id":"group","kind":"not","child":{
            "id":"night","kind":"date_time",
            "time":{"start":"22:00","end":"06:00"},
            "date":{"start":"2026-01-01","end":"2026-01-06"}
          }},
          "steps":[{"id":"wait","kind":"delay","duration_ms":1}]
        }`}
      />
    );
    const original = source();
    const editor = within(screen.getByRole("region", { name: "Only if" }));
    const change = (name: string, value: string) =>
      fireEvent.change(editor.getByLabelText(name), { target: { value } });
    change("End time", "22:00");
    change("Start date", "2026-01-07");
    expect(screen.getAllByRole("alert")).toHaveLength(2);
    expect(source()).toBe(original);
    change("End time", "05:00");
    change("End date", "2026-01-07");
    const toggle = (name: string) =>
      fireEvent.click(editor.getByRole("checkbox", { name }));
    toggle("Date range");
    const withoutDates = source();
    toggle("Date range");
    change("Start date", "2026-01-07");
    expect(source()).toBe(withoutDates);
    toggle("Date range");

    toggle("Date range");
    change("Start date", "2026-01-07");
    change("End date", "2026-01-07");
    toggle("Annual range");
    change("Start month and day", "02-29");
    toggle("Weekdays");
    toggle("Months");
    toggle("Feb");
    toggle("Jan");
    expect(
      readAutomationDocument(source()).definition.conditions
    ).toMatchObject({
      child: {
        time: { start: "22:00", end: "05:00" },
        date: { start: "2026-01-07", end: "2026-01-07" },
        annual: { start: "02-29", end: "12-31" },
        weekdays: ["mon", "tue", "wed", "thu", "fri"],
        months: [2],
      },
    });
    for (const name of ["Time", "Date range", "Annual range", "Weekdays"]) {
      toggle(name);
    }
    expect(
      readAutomationDocument(source()).definition.conditions
    ).toStrictEqual({
      id: "group",
      kind: "not",
      child: { id: "night", kind: "date_time", months: [2] },
    });
  });

  it("lists sequence devices in order under one trigger choice", () => {
    const stages = ["ent_light", "ent_desk", "ent_light"].map((id) => ({
      entity_id: id,
      comparisons: [{ value_pointer: "", operator: "gt", operand: 0 }],
      for_seconds: 5,
    }));
    render(
      <Harness
        source={`{
          "name": "Lights",
          "enabled": false,
          "triggers": [{"kind":"sequence","id":"lights","stages":${JSON.stringify(stages)}}],
          "steps": [{
            "id":"check",
            "kind":"if",
            "conditions":{"id":"start","kind":"trigger","trigger_ids":["lights"]},
            "then":[{"id":"wait","kind":"delay","duration_ms":1}]
          }]
        }`}
      />
    );
    expect(
      screen.getByRole("checkbox", {
        name: /Light, then Desk, then Light/u,
        checked: true,
      })
    ).toBeTruthy();
  });

  it("resets a fractional sensor threshold that projects to a whole brightness", async () => {
    render(
      <Harness
        source={definition("20.0000000000000001").replace(
          "ent_light",
          "ent_sensor"
        )}
      />
    );
    fireEvent.keyDown(screen.getByRole("combobox", { name: "Device" }), {
      key: "ArrowDown",
    });
    fireEvent.click(await screen.findByRole("option", { name: "Light" }));
    expect(source()).toBe(definition("0"));
  });

  it("keeps the exact compatible threshold when changing devices", async () => {
    const original = definition("2.00e1");
    render(<Harness source={original} />);
    fireEvent.keyDown(screen.getByRole("combobox", { name: "Device" }), {
      key: "ArrowDown",
    });
    fireEvent.click(await screen.findByRole("option", { name: "Desk" }));
    expect(source()).toBe(original.replace("ent_light", "ent_desk"));
  });

  it("edits, bounds and removes an optional State age without rounding operands", () => {
    render(<Harness source={definition("9007199254740993")} />);
    fireEvent.click(
      screen.getByRole("button", { name: "Add maximum State age" })
    );
    const age = screen.getByLabelText("Maximum State age · seconds");
    fireEvent.change(age, { target: { value: "0" } });
    expect(age).toHaveProperty("value", "0");
    fireEvent.change(age, { target: { value: "120" } });
    expect(source()).toContain('"max_age_seconds":120');
    fireEvent.click(
      screen.getByRole("button", { name: "Remove maximum State age" })
    );
    expect(source()).not.toContain("max_age_seconds");
    expect(source()).toContain("9007199254740993");
  });

  it("holds partial and out-of-range readings out of the document until corrected", () => {
    render(<Harness source={definition("20")} />);
    const value = screen.getByLabelText("Value (%)");
    for (const draft of ["", "20.", "101"]) {
      fireEvent.change(value, { target: { value: draft } });
      expect(value).toHaveProperty("value", draft);
      expect(value.getAttribute("aria-invalid")).toBe("true");
      expect(source()).toBe(definition("20"));
    }
    fireEvent.change(value, { target: { value: "42" } });
    expect(source()).toBe(definition("42"));
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("wraps and changes Condition groups without rounding existing operands", async () => {
    render(<Harness source={definition("9007199254740993")} />);
    const onlyIf = screen.getByRole("region", { name: "Only if" });
    const changeKind = async (name: string) => {
      const [trigger] = within(onlyIf).getAllByRole("combobox", {
        name: "Condition type",
      });
      fireEvent.keyDown(trigger, { key: "ArrowDown" });
      fireEvent.click(await screen.findByRole("option", { name }));
    };
    await changeKind("All");
    fireEvent.click(screen.getByRole("button", { name: "Add Condition" }));
    const group = JSON.parse(source()).conditions;
    expect(group).toMatchObject({
      id: "state",
      kind: "all",
      children: [
        {
          id: "condition_child_1",
          kind: "entity_state",
          entity_id: "ent_light",
        },
        {
          id: "condition_1",
          kind: "entity_state",
          entity_id: "ent_light",
          operand: 0,
        },
      ],
    });
    await changeKind("None (not any)");
    expect(JSON.parse(source()).conditions).toStrictEqual({
      id: "state",
      kind: "not",
      child: { id: "condition_group_1", kind: "any", children: group.children },
    });
    await changeKind("Any");
    const anyGroup = JSON.parse(source()).conditions;
    await changeKind("All");
    const allGroup = JSON.parse(source()).conditions;
    expect([anyGroup, allGroup]).toStrictEqual([
      { ...group, kind: "any" },
      group,
    ]);
    await changeKind("Not");
    expect(JSON.parse(source()).conditions).toStrictEqual({
      id: "state",
      kind: "not",
      child: { ...group, id: "condition_child_2" },
    });
    expect(source()).toContain('"operand":9007199254740993');
  });
});
