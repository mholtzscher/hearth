import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect } from "storybook/test";

import { Input } from "./input";
import { Label } from "./label";
import { Switch } from "./switch";

const meta = {
  title: "Components/Label",
  component: Label,
  tags: ["ai-generated"],
  args: { htmlFor: "dashboard-name", children: "Dashboard name" },
  render: (args) => (
    <div className="grid gap-2">
      <Label {...args} htmlFor="dashboard-name" />
      <Input id="dashboard-name" defaultValue="Morning overview" />
    </div>
  ),
} satisfies Meta<typeof Label>;
export default meta;
type Story = StoryObj<typeof meta>;

export const NamesItsInput: Story = {
  play: async ({ canvas, userEvent }) => {
    const label = canvas.getByText<HTMLLabelElement>("Dashboard name");
    const input = canvas.getByRole("textbox", { name: "Dashboard name" });
    await expect(label.control).toBe(input);
    await userEvent.click(label);
    await expect(input).toHaveFocus();
  },
};

export const TogglesItsSwitch: Story = {
  args: { htmlFor: "automatic-runs", children: "Automatic Runs" },
  render: (args) => (
    <div className="flex items-center gap-2">
      <Switch id="automatic-runs" />
      <Label {...args} htmlFor={args.htmlFor} />
    </div>
  ),
  play: async ({ canvas, userEvent }) => {
    const control = canvas.getByRole("switch", { name: "Automatic Runs" });
    await userEvent.click(canvas.getByText("Automatic Runs"));
    await expect(control).toHaveAttribute("aria-checked", "true");
  },
};
