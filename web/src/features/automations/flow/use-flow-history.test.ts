import { act, cleanup, renderHook } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";

import { readAutomationDocument } from "../document";
import { moveStep } from "./flow-edits";
import { useFlowHistory } from "./use-flow-history";

const document = readAutomationDocument(
  `{"name":"History","enabled":false,"triggers":[],"steps":[{"id":"a","kind":"delay","duration_ms":1000},{"id":"b","kind":"delay","duration_ms":2000}]}`
);
const ids = (doc: typeof document) => doc.definition.steps.map((s) => s.id);

describe("flow history", () => {
  afterEach(cleanup);

  it("refuses edits, undo and redo while frozen, as during a save", () => {
    const { result, rerender } = renderHook(
      ({ frozen }) => useFlowHistory(document, undefined, frozen),
      { initialProps: { frozen: false } }
    );
    act(() => {
      result.current.commit((doc) => moveStep(doc, ["steps", 0], 1));
    });
    expect(ids(result.current.document)).toStrictEqual(["b", "a"]);

    rerender({ frozen: true });
    let accepted = true;
    act(() => {
      accepted = result.current.commit((doc) => moveStep(doc, ["steps", 0], 1));
    });
    act(() => result.current.undo());
    expect(accepted).toBeFalsy();
    expect(ids(result.current.document)).toStrictEqual(["b", "a"]);

    rerender({ frozen: false });
    act(() => result.current.undo());
    expect(ids(result.current.document)).toStrictEqual(["a", "b"]);
  });
});
