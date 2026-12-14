import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { createAgent } from "@ui-sdk/react/agent";
import { useState } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import type { Entity } from "../../api/types";
import type { Context } from "./condition-editor";
import { editAutomationDocument, readAutomationDocument } from "./document";
import { ReadingFields } from "./reading-fields";

const display = (
  type: string,
  operand: string,
  pointer = "",
  overrides: Partial<Entity> = {}
) => {
  const entity = {
    id: "device",
    type: `hearth.${type}/v1`,
    name: "Device",
    support: {},
    ...overrides,
  } as Entity;
  const initial = readAutomationDocument(
    `{"name":"Reading","enabled":true,"triggers":[],"conditions":{"id":"check","kind":"entity_state","entity_id":"device","value_pointer":"${pointer}","operator":"eq","operand":${operand}},"steps":[{"kind":"delay","id":"wait","duration_ms":1}]}`
  );
  const apply = vi.fn<Context["apply"]>();
  const Harness = () => {
    const [document, setDocument] = useState(initial);
    const comparison = document.definition.conditions;
    if (comparison?.kind !== "entity_state") {
      throw new Error("Missing state");
    }
    return (
      <ReadingFields
        ctx={{
          resources: { entities: [entity] },
          document,
          commit: vi.fn<Context["commit"]>(),
          apply: (path, raw) => {
            apply(path, raw);
            setDocument((current) =>
              editAutomationDocument(current, path, raw)
            );
          },
          sequence: vi.fn<Context["sequence"]>(),
          invalid: {},
          setInvalid: vi.fn<Context["setInvalid"]>(),
        }}
        comparison={comparison}
        path={["conditions"]}
        entityId="device"
      />
    );
  };
  render(<Harness />);
  return apply;
};

describe(ReadingFields, () => {
  afterEach(cleanup);

  it("names a single boolean state without exposing a pointer and saves a boolean", async () => {
    const agent = createAgent();
    const apply = display("power", "true");
    expect(screen.queryByRole("combobox", { name: "Reading" })).toBeNull();
    await expect(
      agent.act({
        steps: [{ ref: "State", action: "setValue", args: ["Off"] }],
      })
    ).resolves.toMatchObject({ ok: true });
    expect(apply).toHaveBeenCalledWith(["conditions", "operand"], "false");
    fireEvent.keyDown(screen.getByRole("combobox", { name: "Comparison" }), {
      key: "ArrowDown",
    });
    await expect(
      screen.findByRole("option", { name: "Is not" })
    ).resolves.toBeTruthy();
    expect(screen.queryByRole("option", { name: "Is above" })).toBeNull();
  });

  it("keeps nonterminating household conversions in JSON without a rounded input", () => {
    const apply = display("speed", "1", "", {
      quantities: {
        "": { unit: "[mi_i]/h", label: "mph", fraction_digits: 1 },
      },
    });
    expect(
      screen.getByText(/in JSON to keep its full precision/u)
    ).toBeTruthy();
    expect(screen.queryByRole("textbox")).toBeNull();
    expect(apply).not.toHaveBeenCalled();
  });

  it("leaves an unknown reading untouched and hides the unsupported source", () => {
    const apply = display("cover", `{"exact":9007199254740993}`, "/vendor");
    expect(screen.getByText(/exact value is preserved/u)).toBeTruthy();
    expect(screen.queryByText(/vendor|9007199254740993/u)).toBeNull();
    expect(apply).not.toHaveBeenCalled();
  });
});
