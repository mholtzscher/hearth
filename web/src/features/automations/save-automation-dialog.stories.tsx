import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, fn } from "storybook/test";

import { expectNoHorizontalOverflow } from "../../../.storybook/play";
import { SaveAutomationDialog } from "./save-automation-dialog";

const meta = {
  title: "Components/Automations/Save Automation dialog",
  component: SaveAutomationDialog,
  tags: ["ai-generated"],
  args: {
    name: "Hallway light at dusk",
    changes: [
      { key: "step:message", label: "Added: Message (Otherwise)" },
      { key: "step:wait", label: "Changed: Wait" },
      { key: "trigger:dusk", label: "Removed: Trigger" },
    ],
    onSave: fn(),
    onClose: fn(),
  },
} satisfies Meta<typeof SaveAutomationDialog>;
export default meta;
type Story = StoryObj<typeof meta>;
export const Desktop: Story = {
  play: async ({ canvas }) => {
    await expect(
      await canvas.findByRole("alertdialog", {
        name: "Save 3 changes to Hallway light at dusk?",
      })
    ).toBeVisible();
  },
};
export const Phone: Story = {
  globals: { viewport: { value: "phone", isRotated: false } },
  play: async ({ canvas, canvasElement }) => {
    await expect(
      await canvas.findByRole("button", { name: "Keep editing" })
    ).toBeVisible();
    await expectNoHorizontalOverflow(canvasElement);
  },
};
