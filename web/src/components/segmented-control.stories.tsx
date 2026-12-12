import type { Meta, StoryObj } from "@storybook/react-vite";
import { useState } from "react";
import type { ComponentProps } from "react";
import { expect, fn, waitFor, within } from "storybook/test";

import { expectNoHorizontalOverflow } from "../../.storybook/play.ts";
import { SegmentedControl } from "./segmented-control.tsx";

const options = [
  { value: "auto", label: "Auto" },
  { value: "sleep", label: "Sleep" },
  { value: "manual", label: "Manual", disabled: true },
];

const meta = {
  title: "Components/SegmentedControl",
  component: SegmentedControl,
  args: { label: "Purifier mode", value: "auto", options, onValueChange: fn() },
} satisfies Meta<typeof SegmentedControl>;
export default meta;
type Story = StoryObj<typeof meta>;

/** The shared surface that marks the selected segment; it has no role or name. */
const selectionOf = (button: HTMLElement) => {
  const surface = button
    .closest('[data-slot="segmented-control"]')
    ?.querySelector<HTMLElement>('[data-slot="segment-selection"]');
  if (!surface) {
    throw new Error("The segmented control has no selection surface.");
  }
  return surface;
};

/** Waits for the selection surface to rest exactly on the button. */
const expectSelectionOn = (button: HTMLElement) => {
  const surface = selectionOf(button);
  return waitFor(() => {
    const segment = button.getBoundingClientRect();
    const selection = surface.getBoundingClientRect();
    expect(Math.abs(selection.left - segment.left)).toBeLessThan(0.5);
    expect(Math.abs(selection.right - segment.right)).toBeLessThan(0.5);
    expect(Math.abs(selection.top - segment.top)).toBeLessThan(0.5);
    expect(Math.abs(selection.bottom - segment.bottom)).toBeLessThan(0.5);
  });
};

const expectSelected = async (button: HTMLElement) => {
  const reference = button.ownerDocument.createElement("span");
  reference.style.backgroundColor =
    "color-mix(in oklch, rgb(167, 123, 255) 16%, transparent)";
  button.ownerDocument.body.append(reference);
  const expectedBackground = getComputedStyle(reference).backgroundColor;
  reference.remove();
  const surface = getComputedStyle(selectionOf(button));
  await expect(surface.backgroundColor).toBe(expectedBackground);
  await expect(surface.boxShadow).toContain(
    "rgb(167, 123, 255) 0px 0px 0px 1px inset"
  );
  await waitFor(() =>
    expect(getComputedStyle(button).color).toBe("rgb(196, 168, 255)")
  );
  await expectSelectionOn(button);
};

const ControlledControl = (args: ComponentProps<typeof SegmentedControl>) => {
  const [value, setValue] = useState(args.value);
  return (
    <form
      onSubmit={(event) => {
        event.preventDefault();
        args.onValueChange("submitted");
      }}
    >
      <SegmentedControl {...args} value={value} onValueChange={setValue} />
    </form>
  );
};

export const Default: Story = {
  play: async ({ canvas, userEvent, args }) => {
    const group = within(canvas.getByRole("group", { name: "Purifier mode" }));
    await expect(group.getByRole("button", { name: "Auto" })).toHaveAttribute(
      "aria-pressed",
      "true"
    );
    await expect(group.getByRole("button", { name: "Sleep" })).toHaveAttribute(
      "aria-pressed",
      "false"
    );
    await expect(group.getByRole("button", { name: "Manual" })).toBeDisabled();
    await expect(
      getComputedStyle(group.getByRole("button", { name: "Auto" })).height
    ).toBe("32px");
    await expectSelected(group.getByRole("button", { name: "Auto" }));
    await expect(
      getComputedStyle(group.getByRole("button", { name: "Sleep" }))
        .backgroundColor
    ).toBe("rgba(0, 0, 0, 0)");
    await expect(
      getComputedStyle(group.getByRole("button", { name: "Manual" })).opacity
    ).toBe("0.5");
    await userEvent.click(group.getByRole("button", { name: "Sleep" }));
    await expect(args.onValueChange).toHaveBeenCalledWith("sleep");
    await expect(group.getByRole("button", { name: "Auto" })).toHaveAttribute(
      "aria-pressed",
      "true"
    );
  },
};

export const Touch: Story = {
  args: { size: "touch" },
  play: async ({ canvas, userEvent, args, canvasElement }) => {
    await userEvent.tab();
    const auto = canvas.getByRole("button", { name: "Auto" });
    await expect(auto).toHaveFocus();
    const style = getComputedStyle(auto);
    await expect(style.height).toBe("44px");
    await expect(style.borderRadius).toBe("4px");
    await expect(style.outlineWidth).toBe("2px");
    await expect(style.outlineStyle).toBe("solid");
    await expect(style.outlineOffset).toBe("3px");
    await waitFor(() =>
      expect(getComputedStyle(auto).outlineColor).toBe("rgb(167, 123, 255)")
    );
    await userEvent.keyboard("{Enter}");
    await expect(args.onValueChange).toHaveBeenCalledWith("auto");
    await userEvent.keyboard("{ArrowRight}");
    await expect(canvas.getByRole("button", { name: "Sleep" })).toHaveFocus();
    await expect(args.onValueChange).toHaveBeenLastCalledWith("sleep");
    await expect(auto).toHaveAttribute("aria-pressed", "true");
    await userEvent.keyboard("{ArrowLeft}");
    await expect(auto).toHaveFocus();
    await expect(args.onValueChange).toHaveBeenCalledTimes(2);
    await userEvent.keyboard(" ");
    await expect(args.onValueChange).toHaveBeenCalledTimes(3);
    await expect(args.onValueChange).toHaveBeenLastCalledWith("auto");
    await expectNoHorizontalOverflow(canvasElement);
  },
};

export const Keyboard: Story = {
  args: {
    value: "sleep",
    options: [
      { value: "off", label: "Off", disabled: true },
      { value: "auto", label: "Auto" },
      { value: "manual", label: "Manual", disabled: true },
      { value: "sleep", label: "Sleep" },
      { value: "boost", label: "Boost" },
    ],
  },
  render: (args) => <ControlledControl {...args} />,
  play: async ({ canvas, userEvent }) => {
    const auto = canvas.getByRole("button", { name: "Auto" });
    const sleep = canvas.getByRole("button", { name: "Sleep" });
    const boost = canvas.getByRole("button", { name: "Boost" });
    await userEvent.tab();
    await expect(sleep).toHaveFocus();
    await userEvent.keyboard("{ArrowLeft}");
    await expect(auto).toHaveFocus();
    await expect(auto).toHaveAttribute("aria-pressed", "true");
    await expect(auto.tabIndex).toBe(0);
    await expect(sleep.tabIndex).toBe(-1);
    await userEvent.keyboard("{ArrowLeft}");
    await expect(boost).toHaveFocus();
    await expect(boost).toHaveAttribute("aria-pressed", "true");
    await userEvent.keyboard("{ArrowRight}");
    await expect(auto).toHaveFocus();
    await userEvent.keyboard("{End}");
    await expect(boost).toHaveFocus();
    await expect(boost).toHaveAttribute("aria-pressed", "true");
    await userEvent.keyboard("{Home}");
    await expect(auto).toHaveFocus();
    await expectSelected(auto);
  },
};

export const ModifiedNavigation: Story = {
  args: { value: "" },
  play: async ({ canvas, userEvent, args }) => {
    await userEvent.tab();
    const auto = canvas.getByRole("button", { name: "Auto" });
    await expect(auto).toHaveFocus();
    const prevented: string[] = [];
    for (const modifier of ["altKey", "metaKey", "ctrlKey", "shiftKey"]) {
      for (const key of ["ArrowLeft", "ArrowRight", "Home", "End"]) {
        const event = new KeyboardEvent("keydown", {
          bubbles: true,
          cancelable: true,
          key,
          [modifier]: true,
        });
        if (!auto.dispatchEvent(event)) {
          prevented.push(`${modifier}+${key}`);
        }
      }
    }
    await expect(prevented).toEqual([]);
    await expect(auto).toHaveFocus();
    await expect(args.onValueChange).not.toHaveBeenCalled();
  },
};

export const DisabledSelection: Story = {
  args: { value: "manual" },
  play: async ({ canvas, userEvent, args }) => {
    await userEvent.tab();
    await expect(canvas.getByRole("button", { name: "Auto" })).toHaveFocus();
    const manual = canvas.getByRole("button", { name: "Manual" });
    await expect(manual).toBeDisabled();
    await expect(manual).toHaveAttribute("aria-pressed", "true");
    await expect(getComputedStyle(selectionOf(manual)).opacity).toBe("0.5");
    await expect(args.onValueChange).not.toHaveBeenCalled();
    await userEvent.keyboard("{End}");
    await expect(canvas.getByRole("button", { name: "Sleep" })).toHaveFocus();
    await expect(args.onValueChange).toHaveBeenCalledTimes(1);
    await expect(args.onValueChange).toHaveBeenCalledWith("sleep");
  },
};

export const Controlled: Story = {
  render: (args) => <ControlledControl {...args} />,
  play: async ({ canvas, userEvent, args }) => {
    await userEvent.click(canvas.getByRole("button", { name: "Sleep" }));
    await expect(canvas.getByRole("button", { name: "Sleep" })).toHaveAttribute(
      "aria-pressed",
      "true"
    );
    await expect(canvas.getByRole("button", { name: "Auto" })).toHaveAttribute(
      "aria-pressed",
      "false"
    );
    await expectSelected(canvas.getByRole("button", { name: "Sleep" }));
    await expect(
      getComputedStyle(canvas.getByRole("button", { name: "Auto" }))
        .backgroundColor
    ).toBe("rgba(0, 0, 0, 0)");
    await expect(args.onValueChange).not.toHaveBeenCalled();
  },
};

export const LongLabels: Story = {
  render: (args) => (
    <div className="grid w-[180px] gap-6">
      {(["default", "touch"] as const).map((size) => (
        <SegmentedControl
          key={size}
          {...args}
          label={`${size} mode`}
          size={size}
          options={[
            {
              value: "auto",
              label: (
                <span className="block">Automatic air quality monitoring</span>
              ),
            },
            {
              value: "sleep",
              label: <span className="block">Quiet night-time operation</span>,
            },
            {
              value: "manual",
              label: <span className="block">Manual fan speed control</span>,
            },
          ]}
        />
      ))}
    </div>
  ),
  play: async ({ canvas, canvasElement, userEvent, args }) => {
    await canvasElement.ownerDocument.fonts.ready;
    const labelChecks: Promise<unknown>[] = [];
    for (const size of ["default", "touch"]) {
      const group = within(canvas.getByRole("group", { name: `${size} mode` }));
      for (const name of [
        "Automatic air quality monitoring",
        "Quiet night-time operation",
        "Manual fan speed control",
      ]) {
        const button = group.getByRole("button", { name });
        const label = within(button).getByText(name);
        const bounds = button.getBoundingClientRect();
        const text = label.getBoundingClientRect();
        labelChecks.push(
          expect(text.top, `${size} ${name}: top`).toBeGreaterThanOrEqual(
            bounds.top
          ),
          expect(text.bottom, `${size} ${name}: bottom`).toBeLessThanOrEqual(
            bounds.bottom
          ),
          expect(text.left, `${size} ${name}: left`).toBeGreaterThanOrEqual(
            bounds.left
          ),
          expect(text.right, `${size} ${name}: right`).toBeLessThanOrEqual(
            bounds.right
          ),
          expect(button.scrollWidth).toBeLessThanOrEqual(button.clientWidth),
          expect(button.scrollHeight).toBeLessThanOrEqual(button.clientHeight)
        );
      }
    }
    await Promise.all(labelChecks);
    const first = within(
      canvas.getByRole("group", { name: "default mode" })
    ).getByRole("button", { name: "Automatic air quality monitoring" });
    const second = within(
      canvas.getByRole("group", { name: "touch mode" })
    ).getByRole("button", { name: "Automatic air quality monitoring" });
    await userEvent.tab();
    await expect(first).toHaveFocus();
    await expect(getComputedStyle(first).outlineWidth).toBe("2px");
    await userEvent.keyboard("{Enter}");
    await expect(args.onValueChange).toHaveBeenCalledWith("auto");
    await userEvent.tab();
    await expect(second).toHaveFocus();
    await expect(getComputedStyle(second).outlineWidth).toBe("2px");
    await userEvent.keyboard(" ");
    await expect(args.onValueChange).toHaveBeenCalledTimes(2);
    await expectNoHorizontalOverflow(canvasElement);
  },
};

export const Disabled: Story = {
  args: { disabled: true },
  play: async ({ canvas, userEvent, args }) => {
    const buttons = canvas.getAllByRole("button");
    await Promise.all(buttons.map((button) => expect(button).toBeDisabled()));
    const selected = canvas.getByRole("button", { name: "Auto" });
    await expect(selected).toHaveAttribute("aria-pressed", "true");
    await expectSelected(selected);
    await expect(getComputedStyle(selected).opacity).toBe("0.5");
    await expect(getComputedStyle(selectionOf(selected)).opacity).toBe("0.5");
    await expect(
      getComputedStyle(canvas.getByRole("button", { name: "Sleep" })).opacity
    ).toBe("0.5");
    await userEvent.click(buttons[1]);
    await expect(args.onValueChange).not.toHaveBeenCalled();
  },
};

const MODES = [
  { value: "off", label: "Off" },
  { value: "heat", label: "Heat" },
  { value: "cool", label: "Cool" },
  { value: "auto", label: "Auto" },
];

/** The selection slides between segments and fades in where nothing was selected. */
export const MotionSelectionShift: Story = {
  name: "Motion · Selection shifts",
  tags: ["motion"],
  args: { label: "Thermostat mode", value: "", options: MODES, size: "touch" },
  render: (args) => (
    <div className="w-[340px]">
      <ControlledControl {...args} />
    </div>
  ),
  play: async ({ canvas, userEvent }) => {
    const off = canvas.getByRole("button", { name: "Off" });
    const surface = selectionOf(off);
    await userEvent.tab();
    await expect(off).toHaveFocus();
    await expect(getComputedStyle(surface).opacity).toBe("0");
    await Promise.all(
      MODES.map(({ label }) =>
        expect(canvas.getByRole("button", { name: label })).toHaveAttribute(
          "aria-pressed",
          "false"
        )
      )
    );

    await userEvent.click(canvas.getByRole("button", { name: "Heat" }));
    await expect(getComputedStyle(surface).transitionProperty).toBe("opacity");
    await expectSelected(canvas.getByRole("button", { name: "Heat" }));

    await userEvent.click(canvas.getByRole("button", { name: "Auto" }));
    const moving = getComputedStyle(surface);
    await expect(moving.transitionProperty).toBe("translate, opacity");
    await expect(moving.transitionDuration).toBe("0.24s");
    await expectSelected(canvas.getByRole("button", { name: "Auto" }));
    await expect(
      getComputedStyle(canvas.getByRole("button", { name: "Heat" })).color
    ).not.toBe("rgb(196, 168, 255)");
  },
};
