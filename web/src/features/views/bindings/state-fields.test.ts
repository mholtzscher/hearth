// @vitest-environment node
import { describe, expect, it } from "vitest";

import { binaryKind, parseStateFields, stateFields } from "./state-fields";

const sensor = { id: "sensor", type: "hearth.binarysensor/v1" };
const root = { value_type: "boolean", presence: "always" };
const reference = { root: "support", path: "/other/kind" };
const catalog = (field: unknown) =>
  parseStateFields({
    $comment: "Test catalog",
    types: { [sensor.type]: { "": field } },
  });

describe("binary kind", () => {
  it("rejects invalid references and annotations on other field types", () => {
    for (const binary_kind of [
      "contact",
      null,
      { ...reference, root: "state" },
      { ...reference, path: "kind" },
      { ...reference, extra: true },
    ]) {
      expect(() => catalog({ ...root, binary_kind })).toThrow("binary_kind");
    }
    expect(() =>
      catalog({ ...root, value_type: "string", binary_kind: reference })
    ).toThrow(/Unrecognized key.*binary_kind/u);
  });

  it.each(["contact", "vibration"])("resolves generated %s", (kind) => {
    const support = { state: { binary_kind: kind } };
    expect(binaryKind({ ...sensor, support })).toBe(kind);
    expect(
      binaryKind({ ...sensor, type: "hearth.switch/v1", support })
    ).toBeUndefined();
  });

  it("uses only the declared root reference", () => {
    const entity = {
      ...sensor,
      support: {
        state: { binary_kind: "contact" },
        other: { kind: "vibration" },
      },
    };
    const original = stateFields[sensor.type];
    try {
      Object.assign(stateFields, catalog({ ...root, binary_kind: reference }));
      expect(binaryKind(entity)).toBe("vibration");
      Object.assign(stateFields, catalog(root));
      expect(binaryKind(entity)).toBeUndefined();
    } finally {
      Object.assign(stateFields, { [sensor.type]: original });
    }
  });

  it("ignores missing, malformed and unknown support values", () => {
    for (const support of [
      {},
      { state: null },
      { state: [] },
      { state: false },
      { state: {} },
      { state: { binary_kind: null } },
      { state: { binary_kind: ["contact"] } },
      { state: { binary_kind: "Contact" } },
      { state: { binary_kind: "motion" } },
    ]) {
      expect(binaryKind({ ...sensor, support })).toBeUndefined();
    }
  });
});
