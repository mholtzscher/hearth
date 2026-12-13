import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, waitFor } from "storybook/test";

import { Button } from "./button";
import {
  Popover,
  PopoverContent,
  PopoverDescription,
  PopoverTitle,
  PopoverTrigger,
} from "./popover";

const meta = {
  title: "Components/Popover",
  component: Popover,
  args: {
    children: (
      <>
        <PopoverTrigger>Reading details</PopoverTrigger>
        <PopoverContent>
          <PopoverTitle>Living room</PopoverTitle>
          <PopoverDescription>21.5 °C · Observed just now</PopoverDescription>
        </PopoverContent>
      </>
    ),
  },
} satisfies Meta<typeof Popover>;
export default meta;
type Story = StoryObj<typeof meta>;

export const OpenAndDismiss: Story = {
  play: async ({ canvas, userEvent }) => {
    const trigger = canvas.getByRole("button", { name: "Reading details" });
    await userEvent.click(trigger);
    const dialog = await canvas.findByRole("dialog", { name: "Living room" });
    await expect(dialog.matches(":popover-open")).toBeTruthy();
    await expect(dialog).toHaveAccessibleDescription(
      "21.5 °C · Observed just now"
    );
    await userEvent.keyboard("{Escape}");
    await waitFor(() => expect(trigger).toHaveFocus());
  },
};

/** The open state exposes the shared surface treatment. */
export const Open: Story = {
  args: { defaultOpen: true },
  play: async ({ canvas }) => {
    const dialog = await canvas.findByRole("dialog", {
      name: "Living room",
    });
    await expect(dialog).toBeVisible();
    const style = getComputedStyle(dialog);
    await expect(dialog.getBoundingClientRect().width).toBeCloseTo(
      Math.min(440, window.innerWidth - 24),
      1
    );
    await expect(Number(style.maxHeight.replace("px", ""))).toBeLessThanOrEqual(
      720
    );
    await Promise.all(
      Object.entries({
        backgroundColor: "rgb(21, 21, 21)",
        color: "rgb(244, 244, 244)",
        borderRadius: "12px",
        padding: "22px",
        fontSize: "14px",
        lineHeight: "21px",
      }).map(([property, value]) =>
        expect(
          style.getPropertyValue(
            property.replaceAll(
              /[A-Z]/gu,
              (letter) => `-${letter.toLowerCase()}`
            )
          ),
          property
        ).toBe(value)
      )
    );
    await expect(style.fontFamily).toContain("Figtree Variable");
    await expect(style.boxShadow).toContain(
      "rgba(0, 0, 0, 0.533) 0px 18px 60px 0px"
    );
  },
};

export const Nested: Story = {
  tags: ["ai-generated"],
  args: {
    children: (
      <>
        <PopoverTrigger>Reading details</PopoverTrigger>
        <PopoverContent>
          <PopoverTitle>Living room</PopoverTitle>
          <Popover>
            <PopoverTrigger>Observation time</PopoverTrigger>
            <PopoverContent>
              <PopoverTitle>Last observation</PopoverTitle>
              <PopoverDescription>12 Dec 2026, 09:13:25 UTC</PopoverDescription>
            </PopoverContent>
          </Popover>
        </PopoverContent>
      </>
    ),
  },
  play: async ({ canvas, userEvent }) => {
    const trigger = canvas.getByRole("button", { name: "Reading details" });
    await userEvent.click(trigger);
    const inner = await canvas.findByRole("button", {
      name: "Observation time",
    });
    await userEvent.click(inner);
    const observation = await canvas.findByRole("dialog", {
      name: "Last observation",
    });
    await userEvent.keyboard("{Escape}");
    await waitFor(() => expect(inner).toHaveFocus());
    await expect(observation).not.toBeInTheDocument();
    await expect(
      canvas.getByRole("dialog", { name: "Living room" })
    ).toBeVisible();
    await userEvent.keyboard("{Escape}");
    await waitFor(() => expect(trigger).toHaveFocus());
  },
};

export const FocusDeparture: Story = {
  tags: ["ai-generated"],
  render: (args) => (
    <>
      <Popover {...args} />
      <Button>Refresh reading</Button>
    </>
  ),
  play: async ({ canvas, userEvent }) => {
    await userEvent.click(
      canvas.getByRole("button", { name: "Reading details" })
    );
    const dialog = await canvas.findByRole("dialog", { name: "Living room" });
    await waitFor(() => expect(dialog).toHaveFocus());
    await userEvent.tab();
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    await expect(
      canvas.getByRole("button", { name: "Refresh reading" })
    ).toHaveFocus();
  },
};

/** Focus moving into another document blurs the window without a press outside. */
export const WindowBlur: Story = {
  tags: ["ai-generated"],
  render: (args) => (
    <>
      <Popover {...args} />
      <iframe
        sandbox="allow-same-origin"
        title="Room report"
        srcDoc="<html lang='en'><title>Room report</title><body><main><a href='#reading'>Latest reading</a></main></body></html>"
      />
    </>
  ),
  play: async ({ canvas, userEvent }) => {
    const frame = canvas.getByTitle("Room report");
    if (!(frame instanceof HTMLIFrameElement)) {
      throw new TypeError("Missing room report frame");
    }
    const reading = await waitFor(() => {
      const link = frame.contentDocument?.querySelector("a");
      if (!link) {
        throw new Error("Waiting for the room report");
      }
      return link;
    });
    await userEvent.click(
      canvas.getByRole("button", { name: "Reading details" })
    );
    const dialog = await canvas.findByRole("dialog", { name: "Living room" });
    await waitFor(() => expect(dialog).toHaveFocus());
    let blurred = false;
    const onBlur = () => {
      blurred = true;
    };
    window.addEventListener("blur", onBlur, { once: true });
    try {
      reading.focus();
      await expect(frame).toHaveFocus();
      await expect(blurred).toBeTruthy();
      await waitFor(() => expect(dialog).not.toBeInTheDocument());
    } finally {
      window.removeEventListener("blur", onBlur);
    }
  },
};
