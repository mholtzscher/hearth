import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { HeldBack, LazyInput } from "./flow-fields";

// Accepts anything but 0; "1.0" is accepted and saves as the same 1.
const onCommit = (value: string) => Number(value) !== 0;

describe("lazy text fields", () => {
  afterEach(cleanup);

  it("clear a refusal once an edit is accepted, even when the value is unchanged", () => {
    const report = vi.fn<(key: string, held: boolean) => void>();
    render(
      <HeldBack.Provider value={report}>
        <LazyInput aria-label="Seconds" value="1" onCommit={onCommit} />
      </HeldBack.Provider>
    );
    const field = screen.getByLabelText("Seconds");
    fireEvent.change(field, { target: { value: "0" } });
    fireEvent.keyDown(field, { key: "Enter" });
    expect(report).toHaveBeenLastCalledWith(expect.any(String), true);
    expect(field.getAttribute("aria-invalid")).toBe("true");

    fireEvent.change(field, { target: { value: "1.0" } });
    fireEvent.keyDown(field, { key: "Enter" });
    expect(report).toHaveBeenLastCalledWith(expect.any(String), false);
    expect(field.getAttribute("aria-invalid")).not.toBe("true");
  });
});
