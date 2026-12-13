import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { createAgent } from "@ui-sdk/react/agent";
import { afterEach, describe, expect, it, vi } from "vitest";

import { TilePower } from "../tile-frame";

describe(TilePower, () => {
  afterEach(cleanup);

  it("accepts a named power action when the observed reading changes", async () => {
    const request = vi.fn<(value: boolean) => void>();
    const power = (on: boolean) => (
      <TilePower canSet enabled title="Desk lamp" on={on} request={request}>
        {on ? "On" : "Off"}
      </TilePower>
    );
    const { rerender } = render(power(false));
    const agent = createAgent();
    const result = agent.act({
      steps: [{ ref: "Desk lamp power", action: "setChecked", args: [true] }],
    });
    await waitFor(() => expect(request.mock.calls).toStrictEqual([[true]]));
    rerender(power(true));
    const outcome = await result;
    expect(outcome.ok).toBeTruthy();
  });

  it("reverses a pending request while the switch still shows observed power", () => {
    const request = vi.fn<(value: boolean) => void>();
    render(
      <TilePower
        canSet
        enabled
        title="Desk lamp"
        on={false}
        requested
        request={request}
      >
        Off
      </TilePower>
    );
    const control = screen.getByRole("switch", { name: "Desk lamp power" });
    expect(control.getAttribute("aria-checked")).toBe("false");
    expect(control.getAttribute("aria-busy")).toBe("true");
    fireEvent.click(control);
    expect(request.mock.calls).toStrictEqual([[false]]);
  });
});
