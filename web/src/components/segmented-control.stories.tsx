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
    ?.querySelector<HTMLElement>('[data-slot="segmented-control-indicator"]');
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
      onReset={() => setValue(args.value)}
      onSubmit={(event) => event.preventDefault()}
    >
      <SegmentedControl
        {...args}
        value={value}
        onValueChange={(next) => {
          setValue(next);
          args.onValueChange(next);
        }}
      />
    </form>
  );
};

export const Default: Story = {
  play: async ({ canvas, userEvent, args }) => {
    const group = within(
      canvas.getByRole("radiogroup", { name: "Purifier mode" })
    );
    await expect(group.getByRole("radio", { name: "Auto" })).toHaveAttribute(
      "aria-checked",
      "true"
    );
    await expect(group.getByRole("radio", { name: "Sleep" })).toHaveAttribute(
      "aria-checked",
      "false"
    );
    await expect(group.getByRole("radio", { name: "Manual" })).toBeDisabled();
    await expect(
      getComputedStyle(group.getByRole("radio", { name: "Auto" })).height
    ).toBe("32px");
    await expectSelected(group.getByRole("radio", { name: "Auto" }));
    await expect(
      getComputedStyle(group.getByRole("radio", { name: "Sleep" }))
        .backgroundColor
    ).toBe("rgba(0, 0, 0, 0)");
    await expect(
      getComputedStyle(group.getByRole("radio", { name: "Manual" })).opacity
    ).toBe("0.5");
    await userEvent.click(group.getByRole("radio", { name: "Sleep" }));
    await expect(args.onValueChange).toHaveBeenCalledWith("sleep");
    await userEvent.click(group.getByRole("radio", { name: "Auto" }));
    await expect(args.onValueChange).toHaveBeenCalledTimes(1);
    await expect(group.getByRole("radio", { name: "Auto" })).toHaveAttribute(
      "aria-checked",
      "true"
    );
  },
};

export const Touch: Story = {
  args: { size: "touch" },
  play: async ({ canvas, userEvent, args, canvasElement }) => {
    await userEvent.tab();
    const auto = canvas.getByRole("radio", { name: "Auto" });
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
    await userEvent.hover(canvas.getByRole("radio", { name: "Sleep" }));
    await expect(style.zIndex).toBe("10");
    await userEvent.keyboard("{Enter}");
    await expect(args.onValueChange).not.toHaveBeenCalled();
    await userEvent.keyboard("{ArrowRight}");
    await expect(canvas.getByRole("radio", { name: "Sleep" })).toHaveFocus();
    await expect(args.onValueChange).toHaveBeenLastCalledWith("sleep");
    await expect(auto).toHaveAttribute("aria-checked", "true");
    await userEvent.keyboard("{ArrowLeft}");
    await expect(auto).toHaveFocus();
    await userEvent.keyboard(" ");
    await expect(args.onValueChange).toHaveBeenCalledTimes(1);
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
    const auto = canvas.getByRole("radio", { name: "Auto" });
    const sleep = canvas.getByRole("radio", { name: "Sleep" });
    const boost = canvas.getByRole("radio", { name: "Boost" });
    await userEvent.tab();
    await expect(sleep).toHaveFocus();
    await userEvent.keyboard("{Home}");
    await expect(sleep).toHaveFocus();
    await expect(sleep).toBeChecked();
    await userEvent.keyboard("{End}");
    await expect(sleep).toHaveFocus();
    await expect(sleep).toBeChecked();
    await userEvent.keyboard("{ArrowLeft}");
    await expect(auto).toHaveFocus();
    await expect(auto).toHaveAttribute("aria-checked", "true");
    await expect(auto.tabIndex).toBe(0);
    await expect(sleep.tabIndex).toBe(-1);
    await userEvent.keyboard("{ArrowLeft}");
    await expect(boost).toHaveFocus();
    await expect(boost).toHaveAttribute("aria-checked", "true");
    await userEvent.keyboard("{ArrowRight}");
    await expect(auto).toHaveFocus();
    await expect(auto).toBeChecked();
    await userEvent.keyboard("{ArrowDown}");
    await expect(sleep).toHaveFocus();
    await expect(sleep).toBeChecked();
    await userEvent.keyboard("{ArrowUp}");
    await expect(auto).toHaveFocus();
    await expect(auto).toBeChecked();
    await expectSelected(auto);
  },
};

export const ModifiedNavigation: Story = {
  args: { value: "unmatched" },
  play: async ({ canvas, userEvent, args }) => {
    await userEvent.tab();
    const auto = canvas.getByRole("radio", { name: "Auto" });
    await expect(auto).toHaveFocus();
    const prevented: string[] = [];
    for (const modifier of ["altKey", "metaKey", "ctrlKey", "shiftKey"]) {
      for (const key of [
        "ArrowLeft",
        "ArrowRight",
        "ArrowUp",
        "ArrowDown",
        "Home",
        "End",
      ]) {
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
    await expect(canvas.getByRole("radio", { name: "Auto" })).toHaveFocus();
    const manual = canvas.getByRole("radio", { name: "Manual" });
    await expect(manual).toBeDisabled();
    await expect(manual).toHaveAttribute("aria-checked", "true");
    await expect(getComputedStyle(selectionOf(manual)).opacity).toBe("0.5");
    await expect(args.onValueChange).not.toHaveBeenCalled();
    await userEvent.keyboard("{ArrowRight}");
    await expect(canvas.getByRole("radio", { name: "Sleep" })).toHaveFocus();
    await expect(args.onValueChange).toHaveBeenCalledTimes(1);
    await expect(args.onValueChange).toHaveBeenCalledWith("sleep");
  },
};

export const Controlled: Story = {
  args: { value: "" },
  render: (args) => <ControlledControl {...args} />,
  play: async ({ canvas, userEvent, args }) => {
    const auto = canvas.getByRole("radio", { name: "Auto" });
    await userEvent.tab();
    await expect(auto).toHaveFocus();
    const form = auto.closest("form");
    const submit = fn();
    form?.addEventListener("submit", submit);
    try {
      await userEvent.keyboard("{Enter}");
      await expect(submit).toHaveBeenCalledTimes(1);
    } finally {
      form?.removeEventListener("submit", submit);
    }
    await expect(auto).not.toBeChecked();
    await expect(args.onValueChange).not.toHaveBeenCalled();
    await userEvent.keyboard(" ");
    await expect(auto).toBeChecked();
    await expect(args.onValueChange).toHaveBeenCalledWith("auto");
    await userEvent.keyboard(" ");
    await userEvent.click(auto);
    await expect(args.onValueChange).toHaveBeenCalledTimes(1);
    await userEvent.click(canvas.getByRole("radio", { name: "Sleep" }));
    await expect(canvas.getByRole("radio", { name: "Sleep" })).toHaveAttribute(
      "aria-checked",
      "true"
    );
    await expect(canvas.getByRole("radio", { name: "Auto" })).toHaveAttribute(
      "aria-checked",
      "false"
    );
    await expectSelected(canvas.getByRole("radio", { name: "Sleep" }));
    await expect(
      getComputedStyle(canvas.getByRole("radio", { name: "Auto" }))
        .backgroundColor
    ).toBe("rgba(0, 0, 0, 0)");
    await expect(args.onValueChange).toHaveBeenCalledTimes(2);
    await expect(args.onValueChange).toHaveBeenLastCalledWith("sleep");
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
      const group = within(
        canvas.getByRole("radiogroup", { name: `${size} mode` })
      );
      for (const name of [
        "Automatic air quality monitoring",
        "Quiet night-time operation",
        "Manual fan speed control",
      ]) {
        const button = group.getByRole("radio", { name });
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
      canvas.getByRole("radiogroup", { name: "default mode" })
    ).getByRole("radio", { name: "Automatic air quality monitoring" });
    const second = within(
      canvas.getByRole("radiogroup", { name: "touch mode" })
    ).getByRole("radio", { name: "Automatic air quality monitoring" });
    await userEvent.tab();
    await expect(first).toHaveFocus();
    await expect(getComputedStyle(first).outlineWidth).toBe("2px");
    await userEvent.tab();
    await expect(second).toHaveFocus();
    await expect(getComputedStyle(second).outlineWidth).toBe("2px");
    await userEvent.keyboard(" ");
    await expect(args.onValueChange).not.toHaveBeenCalled();
    await expectNoHorizontalOverflow(canvasElement);
  },
};

export const Disabled: Story = {
  args: { disabled: true },
  play: async ({ canvas, userEvent, args }) => {
    const buttons = canvas.getAllByRole("radio");
    await Promise.all(buttons.map((button) => expect(button).toBeDisabled()));
    const selected = canvas.getByRole("radio", { name: "Auto" });
    await expect(selected).toHaveAttribute("aria-checked", "true");
    await expectSelected(selected);
    await expect(getComputedStyle(selected).opacity).toBe("0.5");
    await expect(getComputedStyle(selectionOf(selected)).opacity).toBe("0.5");
    await expect(
      getComputedStyle(canvas.getByRole("radio", { name: "Sleep" })).opacity
    ).toBe("0.5");
    await userEvent.click(selected);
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

// Observe the indicator before clicking so a slow interaction can't miss the transition.
const pauseAtMidpoint = (
  surface: HTMLElement,
  property: "opacity" | "translate"
) =>
  waitFor(
    () => {
      const transition = surface
        .getAnimations()
        .find(
          (animation) =>
            animation instanceof CSSTransition &&
            animation.transitionProperty === property
        );
      if (!transition?.effect) {
        throw new Error(
          `No ${property} transition on the selection indicator.`
        );
      }
      transition.pause();
      transition.currentTime =
        Number(transition.effect.getComputedTiming().endTime) / 2;
      return transition;
    },
    { container: surface }
  );

/** The selection fades in, slides between segments and clears immediately. */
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
    const off = canvas.getByRole("radio", { name: "Off" });
    const surface = selectionOf(off);
    await userEvent.tab();
    await expect(off).toHaveFocus();
    await expect(getComputedStyle(surface).opacity).toBe("0");
    await Promise.all(
      MODES.map(({ label }) =>
        expect(canvas.getByRole("radio", { name: label })).toHaveAttribute(
          "aria-checked",
          "false"
        )
      )
    );

    const heat = canvas.getByRole("radio", { name: "Heat" });
    const [fade] = await Promise.all([
      pauseAtMidpoint(surface, "opacity"),
      userEvent.click(heat),
    ]);
    const appearing = getComputedStyle(surface);
    await expect(appearing.transitionProperty).toBe("opacity");
    await expect(appearing.transitionDuration).toBe("0.18s");
    await expect(Number(appearing.opacity)).toBeGreaterThan(0);
    await expect(Number(appearing.opacity)).toBeLessThan(1);
    await expectSelectionOn(heat);
    fade.finish();
    await expect(appearing.opacity).toBe("1");
    await expectSelected(heat);

    const auto = canvas.getByRole("radio", { name: "Auto" });
    const [slide] = await Promise.all([
      pauseAtMidpoint(surface, "translate"),
      userEvent.click(auto),
    ]);
    const moving = getComputedStyle(surface);
    await expect(moving.transitionProperty).toBe("translate");
    await expect(moving.transitionDuration).toBe("0.24s");
    const { left } = surface.getBoundingClientRect();
    await expect(left).toBeGreaterThan(heat.getBoundingClientRect().left);
    await expect(left).toBeLessThan(auto.getBoundingClientRect().left);
    slide.finish();
    await expectSelected(auto);
    await expect(getComputedStyle(heat).color).not.toBe("rgb(196, 168, 255)");

    auto.closest("form")?.reset();
    await waitFor(() => expect(surface).not.toHaveAttribute("data-visible"));
    await expect(getComputedStyle(surface).transitionProperty).toBe("none");
    await expect(canvas.queryByRole("radio", { checked: true })).toBeNull();
    await expect(surface.getAnimations()).toHaveLength(0);
    await expect(surface).not.toBeVisible();
  },
};
