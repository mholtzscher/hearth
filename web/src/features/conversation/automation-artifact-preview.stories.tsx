import type { Meta, StoryObj } from "@storybook/react-vite";
import { http, HttpResponse } from "msw";
import { expect, fn, waitFor } from "storybook/test";

import {
  automationArtifacts,
  createApplicationHandlers,
} from "../../../.storybook/application-fixtures";
import { automation } from "../../../.storybook/automation-fixtures";
import type { AutomationChanges } from "../../api/agent";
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

const suggestedChanges = {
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
} satisfies AutomationChanges;

export const SuggestedChanges: Story = {
  parameters: { applicationScenario: { messages: "automation-replace" } },
  args: {
    artifact: suggestedChanges,
  },
  play: async ({ canvas, userEvent, args }) => {
    await expect(
      await canvas.findByText("Changes to revision 3 · not saved")
    ).toBeVisible();
    await expect(await canvas.findByText("Unsaved draft")).toBeVisible();
    await waitFor(() => expect(canvas.getByText(/· Changed/u)).toBeVisible());
    await userEvent.click(
      canvas.getByRole("button", { name: "Review and save" })
    );
    await expect(args.onSelect).toHaveBeenCalledOnce();
  },
};

export const Applied: Story = {
  parameters: SuggestedChanges.parameters,
  args: {
    ...SuggestedChanges.args,
    onApply: fn(),
    status: "Applied to the draft",
    onSelect: undefined,
  },
  play: async ({ canvas }) => {
    await expect(canvas.queryByText("Unsaved draft")).toBeNull();
    await expect(canvas.getByText("Applied to the draft")).toBeVisible();
    await expect(
      canvas.queryByRole("button", { name: "Apply to draft" })
    ).toBeNull();
    await expect(
      canvas.queryByRole("button", { name: "Review and save" })
    ).toBeNull();
  },
};
export const CouldNotApply: Story = {
  parameters: SuggestedChanges.parameters,
  args: {
    ...SuggestedChanges.args,
    onApply: fn(),
    onSelect: undefined,
    status:
      "Couldn’t apply: The item or its destination is no longer in the draft.",
  },
  play: async ({ canvas, userEvent, args }) => {
    await expect(await canvas.findByText("Unsaved draft")).toBeVisible();
    await userEvent.click(
      canvas.getByRole("button", { name: "Apply to draft" })
    );
    await expect(args.onApply).toHaveBeenCalledOnce();
  },
};

export const ReplacementAfterSave: Story = {
  parameters: SuggestedChanges.parameters,
  args: { artifact: automationArtifacts.replace },
  beforeEach({ msw }) {
    msw.use(
      http.get(`/v1/automations/${automation.id}`, () =>
        HttpResponse.json({ ...automation, revision: 4 })
      )
    );
  },
  play: async ({ canvas }) => {
    await expect(await canvas.findByText("Saved as revision 4")).toBeVisible();
    await expect(canvas.getByRole("button", { name: "Open" })).toBeEnabled();
    await expect(canvas.queryByText("Unsaved draft")).toBeNull();
    await expect(canvas.queryByText(/· Changed/u)).toBeNull();
  },
};

export const SuggestionAfterSave: Story = {
  ...ReplacementAfterSave,
  args: { artifact: suggestedChanges },
};

export const CreateAfterSave: Story = {
  parameters: { applicationScenario: { messages: "automation-create" } },
  args: {
    artifact: automationArtifacts.create,
    linkedAutomationId: automationArtifacts.reference.automation_id,
  },
  play: async ({ canvas }) => {
    await expect(
      await canvas.findByText("Saved as Hallway light at dusk")
    ).toBeVisible();
    await expect(canvas.getByRole("button", { name: "Open" })).toBeEnabled();
    await expect(canvas.queryByText("Unsaved draft")).toBeNull();
  },
};
