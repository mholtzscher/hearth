import type { Meta, StoryObj } from "@storybook/react-vite";
import { useState } from "react";
import { expect, fn, waitFor } from "storybook/test";

import { expectNoHorizontalOverflow } from "../../.storybook/play.ts";
import {
  expectDisabledField,
  expectFieldFocus,
  expectFieldSize,
  expectInvalidField,
} from "./field-story-assertions.ts";
import { Select } from "./select.tsx";
import type { SelectProps } from "./select.tsx";

const ControlledSelect = (args: SelectProps) => {
  const [value, setValue] = useState(args.value);
  return (
    <Select
      {...args}
      value={value}
      onValueChange={(next) => {
        setValue(next);
        args.onValueChange(next);
      }}
    />
  );
};

const meta = {
  title: "Components/Select",
  component: Select,
  tags: ["ai-generated"],
  args: {
    "aria-label": "State field",
    value: "temperature",
    options: [
      { value: "temperature", label: "Temperature" },
      { value: "pressure", label: "Pressure unavailable", disabled: true },
      { value: "humidity", label: "Humidity" },
    ],
    onValueChange: fn(),
  },
  render: (args) => <ControlledSelect {...args} />,
} satisfies Meta<typeof Select>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Selection: Story = {
  play: async ({ args, canvas, userEvent }) => {
    const trigger = canvas.getByRole("combobox", { name: "State field" });
    await userEvent.tab();
    await expectFieldFocus(trigger);
    await userEvent.keyboard("{ArrowDown}");
    await expect(await canvas.findByRole("listbox")).toBeVisible();
    const humidity = canvas.getByRole("option", { name: "Humidity" });
    await expect(
      canvas.getByRole("option", { name: "Pressure unavailable" })
    ).toHaveAttribute("aria-disabled", "true");
    await userEvent.keyboard("{ArrowDown}");
    await waitFor(() => expect(humidity).toHaveFocus());
    await userEvent.keyboard("{Escape}");
    await waitFor(() => expect(trigger).toHaveFocus());
    await expect(trigger).toHaveTextContent("Temperature");
    await expect(args.onValueChange).not.toHaveBeenCalled();
    await userEvent.keyboard("{ArrowDown}");
    await waitFor(() =>
      expect(canvas.getByRole("option", { name: "Temperature" })).toHaveFocus()
    );
    await userEvent.keyboard("{ArrowDown}{Enter}");
    await waitFor(() => expect(trigger).toHaveFocus());
    await expect(trigger).toHaveTextContent("Humidity");
    await expect(args.onValueChange).toHaveBeenCalledTimes(1);
    await expect(args.onValueChange).toHaveBeenCalledWith("humidity");
  },
};

export const ClosedTypeahead: Story = {
  play: async ({ args, canvas, userEvent }) => {
    const trigger = canvas.getByRole("combobox", { name: "State field" });
    await userEvent.tab();
    await userEvent.keyboard("h");
    await expect(trigger).toHaveTextContent("Humidity");
    await expect(trigger).toHaveAttribute("aria-expanded", "false");
    await expect(args.onValueChange).toHaveBeenCalledWith("humidity");
  },
};

export const TouchSelection: Story = {
  args: {
    "aria-label": "Fan",
    size: "touch",
    value: "",
    options: [
      { value: "", label: "Unknown", disabled: true },
      { value: "auto", label: "Automatic" },
    ],
  },
  globals: { viewport: { value: "phone", isRotated: false } },
  play: async ({ args, canvas, canvasElement, userEvent }) => {
    const trigger = canvas.getByRole("combobox", { name: "Fan" });
    await expect(trigger).toHaveTextContent("Unknown");
    await userEvent.pointer({ target: trigger, keys: "[TouchA]" });
    const option = await canvas.findByRole("option", { name: "Automatic" });
    await expectNoHorizontalOverflow(canvasElement);
    await userEvent.pointer({ target: option, keys: "[TouchA]" });
    await expect(trigger).toHaveTextContent("Automatic");
    await expect(args.onValueChange).toHaveBeenCalledTimes(1);
    await expect(args.onValueChange).toHaveBeenCalledWith("auto");
  },
};

export const EmptyChoice: Story = {
  args: {
    "aria-label": "Trend",
    name: "trend",
    value: null,
    options: [
      { value: "", label: "No trend" },
      { value: "24h", label: "Last day" },
    ],
  },
  render: (args) => (
    <form aria-label="Metric">
      <ControlledSelect {...args} />
    </form>
  ),
  play: async ({ args, canvas, userEvent }) => {
    const trigger = canvas.getByRole("combobox", { name: "Trend" });
    const form = canvas.getByRole<HTMLFormElement>("form", { name: "Metric" });
    await expect(trigger).toHaveTextContent(/^$/u);
    await userEvent.click(trigger);
    await userEvent.click(
      await canvas.findByRole("option", { name: "No trend" })
    );
    await expect(trigger).toHaveTextContent("No trend");
    await expect(args.onValueChange).toHaveBeenCalledWith("");
    await expect(new FormData(form).getAll("trend")).toEqual([""]);
    await userEvent.click(trigger);
    await userEvent.click(
      await canvas.findByRole("option", { name: "Last day" })
    );
    await expect(new FormData(form).getAll("trend")).toEqual(["24h"]);
  },
};

export const Disabled: Story = {
  args: { disabled: true },
  play: async ({ canvas }) => {
    await expectDisabledField(canvas.getByRole("combobox"));
  },
};

export const Invalid: Story = {
  args: { "aria-invalid": true },
  play: async ({ canvas }) => {
    await expectInvalidField(canvas.getByRole("combobox"));
  },
};

export const Sizes: Story = {
  render: (args) => (
    <div className="grid gap-3">
      <ControlledSelect {...args} size="default" aria-label="Default size" />
      <ControlledSelect {...args} size="touch" aria-label="Touch size" />
      <ControlledSelect {...args} size="auto" aria-label="Automatic size" />
    </div>
  ),
  play: async ({ canvas, canvasElement }) => {
    await expectFieldSize(
      canvas.getByRole("combobox", { name: "Default size" }),
      "32px"
    );
    await expectFieldSize(
      canvas.getByRole("combobox", { name: "Touch size" }),
      "44px"
    );
    await expectFieldSize(
      canvas.getByRole("combobox", { name: "Automatic size" }),
      matchMedia("(pointer: coarse)").matches ? "44px" : "32px"
    );
    await expectNoHorizontalOverflow(canvasElement);
  },
};
