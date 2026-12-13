import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { createAgent } from "@ui-sdk/react/agent";
import { createRef, useState } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { Label } from "./label.tsx";
import { Select } from "./select.tsx";

const agent = createAgent();
const options = [
  { value: "", label: "Unknown", disabled: true },
  { value: "1", label: "Low" },
  { value: "2", label: "High" },
];

describe(Select, () => {
  afterEach(cleanup);

  it("forwards the label, description, required state and focus ref to the trigger", () => {
    const ref = createRef<HTMLButtonElement>();
    render(
      <>
        <Label htmlFor="fan-speed">Fan speed</Label>
        <Select
          id="fan-speed"
          ref={ref}
          aria-describedby="hint"
          required
          options={options}
          value="1"
          onValueChange={vi.fn<(value: string | null) => void>()}
        />
        <p id="hint">Choose a speed</p>
      </>
    );
    const trigger = screen.getByRole("combobox", {
      name: "Fan speed",
      description: "Choose a speed",
    });
    expect(trigger.getAttribute("aria-required")).toBe("true");
    ref.current?.focus();
    expect(document.activeElement).toBe(trigger);
  });

  it("lets an SDK agent replace a disabled placeholder by label and submit the string value", async () => {
    const onChange = vi.fn<(value: string | null) => void>();
    const Fan = () => {
      const [value, setValue] = useState<string | null>("");
      return (
        <form aria-label="Thermostat">
          <Select
            aria-label="Fan speed"
            name="speed"
            options={options}
            value={value}
            onValueChange={(next) => {
              setValue(next);
              onChange(next);
            }}
          />
        </form>
      );
    };
    render(<Fan />);
    const trigger = screen.getByRole("combobox", { name: "Fan speed" });
    expect(trigger.textContent).toBe("Unknown");
    expect(agent.snapshot().filter((entry) => !entry.offPage)).toMatchObject([
      { component: "select", label: "Fan speed", value: "" },
    ]);
    const result = await agent.act({
      steps: [{ ref: "Fan speed", action: "setValue", args: ["High"] }],
    });
    expect(result).toMatchObject({ ok: true });
    expect(onChange).toHaveBeenCalledExactlyOnceWith("2");
    const form = screen.getByRole<HTMLFormElement>("form");
    expect({
      displayed: trigger.textContent,
      submitted: new FormData(form).getAll("speed"),
    }).toStrictEqual({ displayed: "High", submitted: ["2"] });
  });

  it("skips disabled choices in closed typeahead and omits disabled controls from submission", () => {
    const onValueChange = vi.fn<(value: string | null) => void>();
    render(
      <form aria-label="Thermostat">
        <Select
          aria-label="Fan speed"
          name="fan"
          options={options}
          value="1"
          onValueChange={onValueChange}
        />
        <Select
          aria-label="Backup speed"
          disabled
          name="backup"
          options={options}
          value="2"
          onValueChange={onValueChange}
        />
      </form>
    );
    fireEvent.keyDown(screen.getByRole("combobox", { name: "Fan speed" }), {
      key: "u",
    });
    expect(onValueChange).not.toHaveBeenCalled();
    const form = screen.getByRole<HTMLFormElement>("form");
    expect([...new FormData(form)]).toStrictEqual([["fan", "1"]]);
  });
});
