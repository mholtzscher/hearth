import { cleanup, render } from "@testing-library/react";
import { createAgent } from "@ui-sdk/react/agent";
import { afterEach, describe, expect, it, vi } from "vitest";

import { Button } from "./button";
import {
  DecisionDialog,
  DecisionDialogCancel,
  DecisionDialogDescription,
} from "./decision-dialog";

describe(DecisionDialog, () => {
  afterEach(cleanup);

  it("lets an agent find the named decision and choose the safe answer", async () => {
    const onClose = vi.fn<() => void>();
    const discard = vi.fn<() => void>();
    render(
      <DecisionDialog title="Keep your changes?" onClose={onClose}>
        <DecisionDialogDescription>
          This draft has unsaved changes.
        </DecisionDialogDescription>
        <DecisionDialogCancel render={<Button variant="outline" />}>
          Stay
        </DecisionDialogCancel>
        <Button onClick={discard}>Discard</Button>
      </DecisionDialog>
    );
    const agent = createAgent();
    const decision = agent
      .snapshot()
      .find(({ label }) => label === "Keep your changes?");
    expect(decision?.buttons).toContain("Stay");
    const result = await agent.act({
      steps: [{ ref: "Keep your changes?", action: "press", args: ["Stay"] }],
    });
    expect(result.ok).toBeTruthy();
    expect(onClose).toHaveBeenCalledOnce();
    expect(discard).not.toHaveBeenCalled();
  });
});
