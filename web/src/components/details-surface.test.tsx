import { cleanup, render, screen } from "@testing-library/react";
import { createAgent } from "@ui-sdk/react/agent";
import { useState } from "react";
import { afterEach, describe, expect, it } from "vitest";

import { DetailsSurface } from "./details-surface";

const agent = createAgent();

const Reading = () => {
  const [open, setOpen] = useState(false);
  return (
    <DetailsSurface
      open={open}
      onOpenChange={setOpen}
      trigger={<button type="button">Source</button>}
      title="Reading details"
      description="Living room temperature"
    />
  );
};

describe(DetailsSurface, () => {
  afterEach(cleanup);

  it("lets an agent open Source and dismiss the named reading details", async () => {
    render(<Reading />);
    const controls = agent
      .snapshot()
      .filter((entry) => !entry.offPage && entry.component !== "more");
    const labels = controls.map((entry) => entry.label);
    expect({ allNamed: labels.every(Boolean), labels }).toMatchObject({
      allNamed: true,
      labels: expect.arrayContaining(["Source"]),
    });
    const opened = await agent.act({
      steps: [{ ref: "Source", action: "setOpen", args: [true] }],
    });
    expect(opened).toMatchObject({ ok: true });
    await expect(
      screen.findByRole("dialog", { name: "Reading details" })
    ).resolves.toBeTruthy();
    const closed = await agent.act({
      steps: [
        { ref: "Reading details", action: "press", args: ["Close details"] },
      ],
    });
    expect(closed).toMatchObject({ ok: true });
    expect(screen.queryByRole("dialog")).toBeNull();
  });
});
