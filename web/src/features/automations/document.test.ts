// @vitest-environment node
import { describe, expect, it } from "vitest";

import { editJsonSource } from "../../api/automation-json";
import {
  documentValue,
  editAutomationDocument,
  newAutomationDraft,
  readAutomationDocument,
  sequenceDocument,
  serializeAutomationDocument,
} from "./document";

const literal = String.raw`{"large":9007199254740993,"fraction":123.456789012345678901,"exponent":1E-999,"escaped":"\u0031"}`;
const leaf = (id: string) =>
  `{"id":"${id}","kind":"command","entity_id":"ent_example","operation":"set","parameters":${literal}}`;
const condition = `{"id":"state","kind":"entity_state","entity_id":"ent_example","value_pointer":"","operator":"eq","operand":9007199254740993}`;
const source = `{"name":"Exact","enabled":false,"triggers":[],"variables":${literal},"steps":[${leaf("root")},{"id":"if","kind":"if","conditions":${condition},"then":[${leaf("then")}],"else":[${leaf("else")}]},{"id":"choose","kind":"choose","branches":[{"id":"first","conditions":${condition},"steps":[${leaf("branch")}]}],"default":[${leaf("default")}]}]}`;

describe("exact Automation authoring document", () => {
  it("duplicates the saved definition as an off, unsaved copy with exact literals", () => {
    const { definition } = readAutomationDocument(
      source.replace('"enabled":false', '"enabled":true')
    );
    const copy = newAutomationDraft({
      id: "original",
      revision: 4,
      created_at: "",
      updated_at: "",
      definition,
    });
    expect(copy.mode).toBe("create");
    expect(copy.base).toBeNull();
    expect(copy.dirty).toBeTruthy();
    expect(serializeAutomationDocument(copy.document)).toBe(
      source.replace('"Exact"', '"Copy of Exact"')
    );
    expect(definition.enabled).toBeTruthy();
  });

  it("edits names and nested Conditions while retaining sibling tokens across all arms", () => {
    const document = editAutomationDocument(
      readAutomationDocument(source),
      ["name"],
      '"Renamed"'
    );
    expect(document.source.match(/9007199254740993/gu)).toHaveLength(8);
    expect(document.source).toContain(literal);
    const next = editAutomationDocument(
      document,
      ["steps", 1, "conditions", "operator"],
      '"ne"'
    );
    expect(serializeAutomationDocument(next, 3)).toBe(
      `{"expected_revision":3,"definition":${source.replace('"Exact"', '"Renamed"').replace('"operator":"eq"', '"operator":"ne"')}}`
    );
  });

  it("moves and removes children from only their owning sequence", () => {
    const original = readAutomationDocument(source);
    const moved = sequenceDocument(original, ["steps"], (children) => [
      children[2],
      children[0],
      children[1],
    ]);
    expect(documentValue(moved, ["steps", 0, "default", 0, "parameters"])).toBe(
      literal
    );
    expect(documentValue(moved, ["steps", 2, "then", 0, "parameters"])).toBe(
      literal
    );
    const removed = sequenceDocument(moved, ["steps"], (children) =>
      children.slice(1)
    );
    expect(removed.definition.steps.map((step) => step.id)).toStrictEqual([
      "root",
      "if",
    ]);
    expect(original.source).toBe(source);
  });

  it("adds and removes optional fields without altering escaped keys or opaque numbers", () => {
    const raw = String.raw`{"en\u0061bled":true,"data":{"x":9007199254740993},"expr":"\u0076ars.x"}`;
    const changed = editJsonSource(raw, ["enabled"], "false");
    expect(changed).toContain('"en\\u0061bled":false');
    expect(
      editJsonSource(
        editJsonSource(changed, ["new"], '"ok"'),
        ["new"],
        undefined
      )
    ).toBe(changed);
    expect(
      editJsonSource('{"x":1,"x":2,"other":1e-999}', ["x"], undefined)
    ).toBe('{"other":1e-999}');
  });

  it("uses the canonical schema for all nine Step kinds and rejects mixed literal/expression bindings", () => {
    const draft = newAutomationDraft();
    expect(draft.document.definition.enabled).toBeFalsy();
    for (const [stepSource, message] of [
      [
        '{"kind":"delay","id":"d","duration_ms":0}',
        "/steps/0/duration_ms: must be >= 1",
      ],
      [
        '{"kind":"command","id":"c","entity_id":"e","operation":"set","parameters":{},"parameters_expr":"vars.x"}',
        "/steps/0: must match a schema in anyOf",
      ],
      [
        '{"kind":"if","id":"i","conditions":{"id":"x","kind":"expression","expr":"true"},"then":[]}',
        "/steps/0/then: must NOT have fewer than 1 items",
      ],
    ] as const) {
      expect(() =>
        editAutomationDocument(draft.document, ["steps", 0], stepSource)
      ).toThrow(message);
    }
    expect(() =>
      readAutomationDocument(
        draft.document.source.replace('"name"', '"unknown"')
      )
    ).toThrow("must have required property 'name'");
  });

  it("blocks duplicate IDs and invalid revisions before writes", () => {
    expect(() =>
      readAutomationDocument(source.replace('"id":"then"', '"id":"root"'))
    ).toThrow("/steps/1/then/0/id: Step IDs must be unique across all paths.");
    expect(() =>
      serializeAutomationDocument(newAutomationDraft().document, 0)
    ).toThrow("revision");
  });

  it.each([undefined, 3])(
    "limits writes to 131,072 UTF-8 bytes before revision wrapping (%s)",
    (revision) => {
      const named = source.replace("Exact", "Café");
      const padded =
        named + " ".repeat(131_072 - new TextEncoder().encode(named).length);
      const exact = readAutomationDocument(padded);
      expect(serializeAutomationDocument(exact, revision)).toContain(padded);
      const oversized = readAutomationDocument(`${padded} `);
      expect(() => serializeAutomationDocument(oversized, revision)).toThrow(
        "Automation definitions must fit within 131,072 bytes."
      );
    }
  );

  it("allows the UTF-8 byte limit including 32 wrapped legacy stages", () => {
    const named = source.replace("Exact", "Café");
    const limit = 128 * 1024 + 32 * 11;
    const padded =
      named + " ".repeat(limit - new TextEncoder().encode(named).length);
    expect(readAutomationDocument(padded).definition.name).toBe("Café");
    expect(() => readAutomationDocument(`${padded} `)).toThrow(
      "Automation definitions must fit within 131,424 bytes."
    );
  });

  it("preserves every binding kind and all nine canonical Step variants during sibling edits", () => {
    const expressionCondition =
      '{"id":"expr","kind":"expression","expr":"\\u0076ars.ready"}';
    const steps = [
      '{"id":"command","kind":"command","entity_id":"ent_example","operation":"set","parameters_expr":"\\u0076ars.parameters"}',
      '{"id":"notify","kind":"notification","destination_id":"ndst_01920000-0000-7000-8000-000000000001","title_expr":"\\u0076ars.title","message":"\\u0048ello"}',
      `{"id":"function","kind":"function","adapter_id":"example","function_key":"refresh","contract_fingerprint":"sha256-v1:${"a".repeat(64)}","arguments_expr":"\\u0076ars.arguments"}`,
      '{"id":"read","kind":"read_state","entity_id":"ent_example","value_pointer":""}',
      '{"id":"assign","kind":"set_variables","assignments":{"large":9007199254740993},"assignments_expr":{"next":"\\u0076ars.large + 1"}}',
      '{"id":"child","kind":"sub_automation","automation_id":"aut_01920000-0000-7000-8000-000000000001"}',
      '{"id":"delay","kind":"delay","duration_ms":1000}',
      `{"id":"if","kind":"if","conditions":${expressionCondition},"then":[{"id":"then","kind":"delay","duration_ms":10}]}`,
      `{"id":"choose","kind":"choose","branches":[{"id":"first","conditions":${expressionCondition},"steps":[{"id":"branch","kind":"delay","duration_ms":20}]}]}`,
    ];
    const bindingsSource = `{"name":"Bindings","enabled":false,"variables_expr":{"origin":"\\u0074rigger.kind"},"triggers":[{"id":"observed","kind":"observation","entity_id":"ent_example","dispositions":["applied"],"comparisons":[{"value_pointer":"","operator":"eq","operand":9007199254740993}]}],"steps":[${steps.join(",")}]}`;
    const original = readAutomationDocument(bindingsSource);
    expect(
      new Set(original.definition.steps.map((step) => step.kind)).size
    ).toBe(9);
    const next = editAutomationDocument(original, ["name"], '"Changed"');
    expect(serializeAutomationDocument(next)).toBe(
      bindingsSource.replace('"Bindings"', '"Changed"')
    );
    for (const step of steps) {
      expect(next.source).toContain(step);
    }
  });
});
