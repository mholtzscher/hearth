import { cleanup, render, screen } from "@testing-library/react";
import { createAgent } from "@ui-sdk/react/agent";
import { useState } from "react";
import { afterEach, describe, expect, it } from "vitest";

import { Checkbox } from "./checkbox.tsx";
import { Input } from "./input.tsx";
import { NumberInput } from "./number-input.tsx";
import { Textarea } from "./textarea.tsx";

const DashboardFields = () => {
  const [title, setTitle] = useState("");
  const [notes, setNotes] = useState("");
  const [days, setDays] = useState<number | null>(null);
  const [confirm, setConfirm] = useState(false);
  return (
    <>
      <Input
        aria-label="Dashboard name"
        value={title}
        onChange={(event) => setTitle(event.currentTarget.value)}
      />
      <Textarea
        aria-label="Notes"
        value={notes}
        onChange={(event) => setNotes(event.currentTarget.value)}
      />
      <NumberInput
        aria-label="Forecast days"
        min={1}
        max={7}
        value={days}
        onValueChange={setDays}
      />
      <Checkbox
        aria-label="Confirm before opening"
        checked={confirm}
        onCheckedChange={setConfirm}
      />
      <output>{JSON.stringify({ title, notes, days, confirm })}</output>
    </>
  );
};

describe("Shared dashboard fields", () => {
  afterEach(cleanup);

  it("lets an SDK agent discover and edit controlled fields by name", async () => {
    render(<DashboardFields />);
    const agent = createAgent();
    const labels = agent.snapshot().map((entry) => entry.label);
    const steps = [
      { ref: "Dashboard name", action: "setValue", args: ["Home"] },
      { ref: "Notes", action: "setValue", args: ["Hall\nKitchen"] },
      { ref: "Forecast days", action: "setValue", args: [5] },
      { ref: "Confirm before opening", action: "setChecked", args: [true] },
    ];
    for (const step of steps) {
      expect(labels).toContain(step.ref);
    }
    const result = await agent.act({ steps });
    expect(result.ok).toBeTruthy();
    expect(screen.getByRole("status").textContent).toBe(
      JSON.stringify({
        title: "Home",
        notes: "Hall\nKitchen",
        days: 5,
        confirm: true,
      })
    );
  });
});
