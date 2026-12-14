import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { createAgent } from "@ui-sdk/react/agent";
import { afterEach, describe, expect, it, vi } from "vitest";

import { Disclosure, HeldBack, LazyInput } from "./flow-fields";

// Accepts anything but 0; "1.0" is accepted and saves as the same 1.
const onCommit = (value: string) => Number(value) !== 0;

describe("lazy text fields", () => {
  afterEach(cleanup);

  it("preserves multiline draft text across a collapsed disclosure and commits on blur", async () => {
    const save = vi.fn<(value: string) => boolean>(() => true);
    render(
      <Disclosure label="Advanced">
        <LazyInput
          multiline
          aria-label="Message"
          value="Hello"
          onCommit={save}
        />
      </Disclosure>
    );
    const toggle = screen.getByRole("button", { name: "Advanced" });
    const states = [toggle.getAttribute("aria-expanded")];
    fireEvent.click(toggle);
    states.push(toggle.getAttribute("aria-expanded"));
    const agent = createAgent();
    const result = await agent.act({
      steps: [{ ref: "Message", action: "setValue", args: ["Hello\nHome"] }],
    });
    expect(result.ok).toBeTruthy();
    const message = screen.getByLabelText("Message");
    fireEvent.keyDown(message, { key: "Enter" });
    fireEvent.click(toggle);
    states.push(toggle.getAttribute("aria-expanded"));
    fireEvent.click(toggle);
    states.push(toggle.getAttribute("aria-expanded"));
    expect(states).toStrictEqual(["false", "true", "false", "true"]);
    const reopened = screen.getByRole<HTMLTextAreaElement>("textbox", {
      name: "Message",
    });
    expect(reopened.value).toBe("Hello\nHome");
    expect(save).not.toHaveBeenCalled();
    fireEvent.blur(reopened);
    expect(save).toHaveBeenCalledWith("Hello\nHome");
  });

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
