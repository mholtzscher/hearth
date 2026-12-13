import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, fn } from "storybook/test";

import { Checkbox } from "./checkbox.tsx";
import { expectFieldFocus } from "./field-story-assertions.ts";

const meta = {
  title: "Components/Checkbox",
  component: Checkbox,
  tags: ["ai-generated"],
  args: { size: "auto", name: "confirm", value: "open" },
  render: (args) => (
    <form aria-label="Cover settings">
      <label className="text-label inline-flex items-center gap-2">
        <Checkbox {...args} />
        Confirm before opening
      </label>
    </form>
  ),
} satisfies Meta<typeof Checkbox>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Confirmation: Story = {
  args: { onCheckedChange: fn() },
  play: async ({ args, canvas, userEvent }) => {
    const checkbox = canvas.getByRole("checkbox", {
      name: "Confirm before opening",
    });
    const form = canvas.getByRole<HTMLFormElement>("form");
    await userEvent.tab();
    await expectFieldFocus(checkbox);
    await userEvent.keyboard(" ");
    await expect(checkbox).toBeChecked();
    await expect(args.onCheckedChange).toHaveBeenCalledWith(true);
    await expect(new FormData(form).get("confirm")).toBe("open");
    await userEvent.click(canvas.getByText("Confirm before opening"));
    await expect(checkbox).not.toBeChecked();
    await expect(new FormData(form).has("confirm")).toBe(false);
  },
};

export const Disabled: Story = {
  args: { defaultChecked: true, disabled: true },
  play: async ({ canvas, userEvent }) => {
    await userEvent.click(canvas.getByText("Confirm before opening"));
    await expect(canvas.getByRole("checkbox")).toBeChecked();
    await expect(
      new FormData(canvas.getByRole<HTMLFormElement>("form")).has("confirm")
    ).toBe(false);
  },
};
