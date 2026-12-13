import { cleanup, render } from "@testing-library/react";
import { createAgent } from "@ui-sdk/react/agent";
import { afterEach, describe, expect, it, vi } from "vitest";

import { Button } from "./button.tsx";

describe(Button, () => {
  afterEach(cleanup);

  it("exposes named actions to the agent only while available", async () => {
    const agent = createAgent();
    const save = vi.fn<() => void>();
    const { rerender } = render(<Button onClick={save}>Save dashboard</Button>);
    expect(agent.snapshot()).toContainEqual(
      expect.objectContaining({
        component: "button",
        label: "Save dashboard",
        actions: ["press"],
      })
    );

    const result = await agent.act({
      steps: [{ ref: "Save dashboard", action: "press" }],
    });
    expect(result.ok).toBeTruthy();
    expect(save).toHaveBeenCalledOnce();

    rerender(
      <Button disabled onClick={save}>
        Save dashboard
      </Button>
    );
    expect(agent.snapshot()).toContainEqual(
      expect.objectContaining({
        label: "Save dashboard",
        disabled: true,
        actions: [],
      })
    );
  });
});
