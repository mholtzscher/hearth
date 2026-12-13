import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, fn } from "storybook/test";

import { expectFieldSize } from "./field-story-assertions.ts";
import { NumberInput } from "./number-input.tsx";

const meta = {
  title: "Components/NumberInput",
  component: NumberInput,
  tags: ["ai-generated"],
  args: {
    "aria-label": "Forecast hours",
    defaultValue: 12,
    min: 6,
    max: 48,
    step: 6,
    size: "auto",
    locale: "en",
  },
} satisfies Meta<typeof NumberInput>;
export default meta;
type Story = StoryObj<typeof meta>;

export const ClampOnEnter: Story = {
  args: { onValueCommit: fn() },
  play: async ({ args, canvas, userEvent }) => {
    const input = canvas.getByLabelText("Forecast hours");
    await userEvent.clear(input);
    await userEvent.type(input, "99{Enter}");
    await expect(input).toHaveDisplayValue("48");
    await expect(args.onValueCommit).toHaveBeenCalledWith(
      48,
      expect.anything()
    );
  },
};

export const RoundOnBlur: Story = {
  args: { onValueCommit: fn(), size: "touch" },
  play: async ({ args, canvas, userEvent }) => {
    const input = canvas.getByLabelText("Forecast hours");
    await expectFieldSize(input, "44px");
    await userEvent.clear(input);
    await userEvent.type(input, "23");
    await userEvent.tab();
    await expect(input).toHaveDisplayValue("24");
    await expect(args.onValueCommit).toHaveBeenCalledWith(
      24,
      expect.anything()
    );
  },
};
