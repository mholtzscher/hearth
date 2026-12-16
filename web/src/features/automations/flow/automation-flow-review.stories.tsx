import type { Meta, StoryObj } from "@storybook/react-vite";
import { useState } from "react";
import { expect, fn, userEvent, waitFor } from "storybook/test";

import { expectNoHorizontalOverflow } from "../../../../.storybook/play";
import type { AutomationChanges } from "../../../api/agent";
import { readAutomationDocument } from "../document";
import { AutomationFlow } from "./automation-flow";
import type { AutomationFlowProps } from "./automation-flow";
import { flowMeta, node, phone, placed } from "./flow-story-helpers";

const base = readAutomationDocument(
  '{"name":"Porch lights","enabled":false,"triggers":[],"steps":[{"kind":"delay","id":"pause","duration_ms":300000},{"kind":"delay","id":"extra","duration_ms":60000}]}'
);
const proposal: AutomationChanges = {
  kind: "hearth.automation_changes",
  schema_version: 1,
  artifact_id: "aart_019a5b00-0000-7000-8000-000000000002",
  base: { mode: "create", definition_sha256: "0".repeat(64) },
  summary: "Wait ten minutes, then remember that the porch is ready.",
  changes: [
    {
      op: "set",
      target: "step:pause",
      pointer: "/duration_ms",
      value: 600_000,
    },
    {
      op: "insert",
      at: { after: "step:pause" },
      value: {
        id: "ready",
        kind: "set_variables",
        assignments: { porch_ready: true },
      },
    },
    { op: "remove", target: "step:extra" },
  ],
  definition_json:
    '{"name":"Porch lights","enabled":false,"triggers":[],"steps":[{"kind":"delay","id":"pause","duration_ms":600000},{"kind":"set_variables","id":"ready","assignments":{"porch_ready":true}}]}',
};

const Editor = (args: AutomationFlowProps) => {
  const [decision, setDecision] = useState("");
  return (
    <>
      {decision && <output>{decision}</output>}
      <AutomationFlow
        {...args}
        review={decision ? undefined : args.review}
        onReview={(id, value) => {
          args.onReview?.(id, value);
          setDecision(value);
        }}
      />
    </>
  );
};

const meta = {
  title: "Components/Automations/Flow/Review",
  component: AutomationFlow,
  tags: ["ai-generated"],
  decorators: flowMeta.decorators,
  beforeEach: flowMeta.beforeEach,
  parameters: flowMeta.parameters,
  args: {
    document: base,
    review: proposal,
    variant: "panel",
    mode: "edit",
    onChange: fn(),
    onReview: fn(),
    onFocusTarget: fn(),
    headingLevel: 2,
    showHeading: true,
  },
  render: (args) => <Editor {...args} />,
} satisfies Meta<typeof AutomationFlow>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Pending: Story = {
  play: async ({ canvas, canvasElement, args }) => {
    await placed(canvasElement);
    await expect(node(canvasElement, "ready")).toHaveTextContent("Added");
    await expect(node(canvasElement, "pause")).toHaveTextContent("Changed");
    await expect(canvas.getByText(/Removed Wait/u)).toBeVisible();
    await userEvent.click(
      canvas.getByRole("button", { name: /Wait: 5 minutes/u })
    );
    await waitFor(() =>
      expect(args.onFocusTarget).toHaveBeenCalledWith("step:pause")
    );
    await expect(
      await canvas.findAllByText(/Wait: 5 minutes → 10 minutes/u)
    ).toHaveLength(2);
  },
};
export const Phone: Story = {
  globals: phone,
  play: async ({ canvas, canvasElement }) => {
    await placed(canvasElement);
    await userEvent.click(
      canvas.getByRole("checkbox", { name: /Include Removed/u })
    );
    await expect(node(canvasElement, "extra")).toBeVisible();
    await expectNoHorizontalOverflow(canvasElement);
  },
};
export const CouldNotApply: Story = {
  args: {
    document: readAutomationDocument(
      '{"name":"My porch","enabled":false,"triggers":[],"steps":[{"kind":"delay","id":"pause","duration_ms":300000}]}'
    ),
  },
  play: async ({ canvas }) => {
    await expect(await canvas.findByText(/Couldn’t apply/u)).toBeVisible();
    const failed = canvas.getByRole("checkbox", { name: /Include Removed/u });
    await expect(failed).not.toBeChecked();
    await expect(failed).toHaveAttribute("aria-disabled", "true");
    await expect(
      canvas.getByRole("button", { name: "Accept all" })
    ).toBeDisabled();
    await expect(
      canvas.getByRole("button", { name: "Accept selected" })
    ).toBeEnabled();
  },
};
export const Accepted: Story = {
  play: async ({ canvas, args, canvasElement }) => {
    await placed(canvasElement);
    await userEvent.click(canvas.getByRole("button", { name: "Accept all" }));
    await expect(args.onReview).toHaveBeenCalledWith(
      proposal.artifact_id,
      "Accepted"
    );
    await expect(await canvas.findByText("Accepted")).toBeVisible();
    await expect(canvas.getByRole("button", { name: "Undo" })).toBeEnabled();
  },
};
export const AcceptSubsetAndUndo: Story = {
  play: async ({ canvas, args, canvasElement }) => {
    await placed(canvasElement);
    await userEvent.click(
      canvas.getByRole("checkbox", { name: /Include Removed/u })
    );
    await userEvent.click(
      canvas.getByRole("button", { name: "Accept selected" })
    );
    await expect(args.onReview).toHaveBeenCalledWith(
      proposal.artifact_id,
      "Partly accepted"
    );
    await expect(node(canvasElement, "extra")).toBeVisible();
    await expect(node(canvasElement, "ready")).toBeVisible();
    await userEvent.click(canvas.getByRole("button", { name: "Undo" }));
    await waitFor(() => expect(args.onChange).toHaveBeenLastCalledWith(base));
    await expect(canvas.getByRole("button", { name: "Undo" })).toBeDisabled();
  },
};
export const Rejected: Story = {
  play: async ({ canvas, args }) => {
    await userEvent.click(canvas.getByRole("button", { name: "Reject" }));
    await expect(args.onReview).toHaveBeenCalledWith(
      proposal.artifact_id,
      "Rejected"
    );
    await expect(args.onChange).not.toHaveBeenCalled();
    await expect(canvas.getByRole("button", { name: "Undo" })).toBeDisabled();
  },
};
