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
      {
        key: "trigger:morning",
        kind: "Removed",
        label: "Trigger · Every day at 7:00 AM",
      },
      {
        key: "trigger:night",
        kind: "Changed",
        label: "When · Every day at 10:30 PM",
        next: "Every day at 11:00 PM",
      },
      {
        key: "enabled",
        kind: "Changed",
        label: "Automatic Runs · Off",
        next: "On",
      },
      {
        key: "step:light",
        kind: "Changed",
        label: "Brightness (Living room color light) · 40%",
        next: "25%",
      },
      {
        key: "step:wait",
        kind: "Changed",
        label: "Wait · 10 minutes",
        next: "5 minutes",
      },
      { key: "step:notice", kind: "Changed", label: "Message · title changed" },
      {
        key: "step:message",
        kind: "Added",
        label:
          'Message (Otherwise) · "The garage door is closed for the night."',
      },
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
        name: "Save 7 changes to Hallway light at dusk?",
      })
    ).toBeVisible();
    const rows = canvas.getAllByRole("listitem");
    await expect(rows[0]).toHaveTextContent(
      "−Removed: Trigger · Every day at 7:00 AM"
    );
    await expect(rows[4]).toHaveTextContent(
      "~Changed: Wait · 10 minutes to 5 minutes"
    );
    await expect(rows[5]).toHaveTextContent(
      "~Changed: Message · title changed"
    );
    await expect(rows[6]).toHaveTextContent("+Added: Message (Otherwise)");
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
