import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, fn } from "storybook/test";

import {
  automationArtifacts,
  createApplicationHandlers,
} from "../../../.storybook/application-fixtures";
import { AutomationArtifactPreview } from "./automation-artifact-preview";

const meta = {
  title: "Components/Automations/Artifact preview",
  component: AutomationArtifactPreview,
  tags: ["ai-generated"],
  args: {
    artifact: automationArtifacts.reference,
    open: false,
    active: true,
    onSelect: fn(),
  },
  parameters: {
    docs: {
      description: {
        component:
          "An Automation tool result in a conversation reply. A saved reference loads the current definition from Core; proposals render their own definition.",
      },
    },
  },
  beforeEach({ msw, parameters }) {
    msw.use(...createApplicationHandlers(parameters.applicationScenario));
  },
} satisfies Meta<typeof AutomationArtifactPreview>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Missing: Story = {
  parameters: { applicationScenario: { messages: "automation-missing" } },
  play: async ({ canvas }) => {
    await expect(await canvas.findByRole("alert")).toHaveTextContent(
      "This Automation no longer exists. Its earlier tool result is retained below."
    );
    await expect(canvas.getByRole("button", { name: "Open" })).toBeEnabled();
  },
};

export const Loading: Story = {
  args: { onSelect: undefined },
  parameters: { applicationScenario: { messages: "automation-loading" } },
  play: async ({ canvas }) => {
    await expect(await canvas.findByText("Loading Automation…")).toBeVisible();
    await expect(canvas.queryByRole("button", { name: "Open" })).toBeNull();
    await expect(
      canvas.getByText("Saved reference · current definition")
    ).toBeVisible();
  },
};

export const SuggestedChanges: Story = {
  parameters: { applicationScenario: { messages: "automation-replace" } },
  args: {
    artifact: {
      kind: "hearth.automation_changes",
      schema_version: 1,
      artifact_id: automationArtifacts.replace.artifact_id,
      base: {
        mode: "replace",
        automation_id: automationArtifacts.replace.automation_id,
        expected_revision: 3,
        definition_sha256: "a".repeat(64),
      },
      summary: "Turn on the hallway light at 5 pm and rename the Automation",
      changes: [
        {
          op: "set",
          target: "trigger:evening",
          pointer: "/expression",
          value: "0 17 * * *",
        },
        {
          op: "set",
          target: "automation",
          pointer: "/name",
          value: "Hallway light before dinner",
        },
      ],
      definition_json: automationArtifacts.replace.definition_json,
    },
  },
  play: async ({ canvas, userEvent, args }) => {
    await expect(
      canvas.getByText("Changes to revision 3 · not saved")
    ).toBeVisible();
    await expect(canvas.getByText("Unsaved draft")).toBeVisible();
    await expect(await canvas.findByText(/· Changed/u)).toBeVisible();
    await userEvent.click(
      canvas.getByRole("button", { name: "Review and save" })
    );
    await expect(args.onSelect).toHaveBeenCalledOnce();
  },
};

export const Applied: Story = {
  args: {
    ...SuggestedChanges.args,
    status: "Applied to the draft",
    onSelect: undefined,
  },
  play: async ({ canvas }) => {
    await expect(canvas.queryByText("Unsaved draft")).toBeNull();
    await expect(canvas.getByText("Applied to the draft")).toBeVisible();
    await expect(
      canvas.queryByRole("button", { name: "Review and save" })
    ).toBeNull();
  },
};
export const CouldNotApply: Story = {
  args: {
    ...SuggestedChanges.args,
    onSelect: undefined,
    status:
      "Couldn’t apply: The item or its destination is no longer in the draft.",
  },
  play: async ({ canvas }) => {
    await expect(canvas.getByText("Unsaved draft")).toBeVisible();
  },
};
