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
      entities: [light],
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
  const { conditions } = document.definition;
  return (
    <>
      {conditions && (
        <section aria-label="Only if">
          <Condition
            ctx={ctx}
            value={conditions}
            path={["conditions"]}
            reached={false}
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
          operand: true,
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
