import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, fireEvent, fn, waitFor } from "storybook/test";

import { DeviceSlider } from "./device-slider";

const meta = {
  title: "Components/Controls/DeviceSlider",
  component: DeviceSlider,
  tags: ["ai-generated"],
  args: {
    label: "Color temperature",
    min: -495,
    max: -155,
    value: -370,
    step: 5,
    valueText: (value) => `${-value} mired`,
    spectrum: "linear-gradient(90deg,#ff9f43,#fff1de,#a8c8ff)",
    disabled: false,
    onCommit: fn(),
  },
} satisfies Meta<typeof DeviceSlider>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Temperature: Story = {
  play: async ({ canvas, args, userEvent }) => {
    const slider = canvas.getByRole("slider", { name: "Color temperature" });
    const track = slider.closest('[data-slot="slider-track"]');
    const thumb = slider.closest('[data-slot="slider-thumb"]');
    if (!(track && thumb)) {
      throw new Error("Missing device slider parts");
    }
    await expect(track.getBoundingClientRect().height).toBe(4);
    await expect(thumb.getBoundingClientRect().width).toBe(18);
    await expect(thumb.getBoundingClientRect().height).toBe(18);
    await expect(getComputedStyle(track).backgroundImage).toContain(
      "linear-gradient"
    );
    slider.focus();
    await userEvent.keyboard("{ArrowRight}{PageUp}");
    await expect(slider).toHaveAttribute("aria-valuetext", "315 mired");
    await expect(args.onCommit).not.toHaveBeenCalled();
    await userEvent.tab();
    await expect(args.onCommit).toHaveBeenCalledTimes(1);
    await expect(args.onCommit).toHaveBeenCalledWith(-315);
  },
};

export const ConfirmCurrentTemperature: Story = {
  args: { value: -325 },
  play: async ({ canvas, args, userEvent }) => {
    const slider = canvas.getByRole("slider", { name: "Color temperature" });
    const thumb = slider.closest('[data-slot="slider-thumb"]');
    if (!thumb) {
      throw new Error("Missing temperature thumb");
    }
    const { left, top, width, height } = thumb.getBoundingClientRect();
    await userEvent.pointer({
      target: thumb,
      coords: { clientX: left + width / 2, clientY: top + height / 2 },
      keys: "[MouseLeft]",
    });
    await expect(args.onCommit).toHaveBeenCalledTimes(1);
    await expect(args.onCommit).toHaveBeenCalledWith(-325);
  },
};

export const FastRelease: Story = {
  args: { value: -325 },
  play: async ({ canvas, args }) => {
    const slider = canvas.getByRole("slider", { name: "Color temperature" });
    const track = slider.closest('[data-slot="slider-track"]');
    if (!track) {
      throw new Error("Missing temperature track");
    }
    const { left, right, top, width, height } = track.getBoundingClientRect();
    const center = left + width / 2;
    const pointer = {
      pointerType: "mouse",
      pointerId: 1,
      isPrimary: true,
      button: 0,
      buttons: 1,
      clientY: top + height / 2,
      bubbles: true,
    };
    const releaseAt = async (clientX: number) => {
      await fireEvent.pointerDown(track, { ...pointer, clientX: center });
      await fireEvent.pointerMove(track, { ...pointer, clientX: left });
      await waitFor(() =>
        expect(slider).toHaveAttribute("aria-valuetext", "495 mired")
      );
      // Dispatch together so no animation frame can flush the final move.
      track.dispatchEvent(
        new PointerEvent("pointermove", { ...pointer, clientX })
      );
      track.dispatchEvent(
        new PointerEvent("pointerup", { ...pointer, buttons: 0, clientX })
      );
      const frame = Promise.withResolvers<number>();
      requestAnimationFrame(frame.resolve);
      await frame.promise;
    };
    await releaseAt(right);
    await expect(args.onCommit).toHaveBeenCalledTimes(1);
    await expect(args.onCommit).toHaveBeenNthCalledWith(1, -155);
    await releaseAt(center);
    await expect(args.onCommit).toHaveBeenCalledTimes(2);
    await expect(args.onCommit).toHaveBeenNthCalledWith(2, -325);
  },
};

export const Disabled: Story = {
  args: { disabled: true },
  play: async ({ canvas, args, userEvent }) => {
    const slider = canvas.getByRole("slider", { name: "Color temperature" });
    await expect(slider).toBeDisabled();
    await userEvent.tab();
    await expect(slider).not.toHaveFocus();
    await expect(slider).toHaveAttribute("aria-valuetext", "370 mired");
    await expect(args.onCommit).not.toHaveBeenCalled();
  },
};
