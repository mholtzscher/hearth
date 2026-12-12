import type { Meta, StoryObj } from "@storybook/react-vite";
import { http } from "msw";
import { expect, fireEvent, waitFor } from "storybook/test";

import { withPendingCommand } from "../../../../.storybook/command-gate";
import { fixtureEntity } from "../../../../.storybook/fixtures";
import { coreFixture } from "../../../../.storybook/msw-handlers";
import { useObservedEntity } from "../../../../.storybook/use-observed-entity";
import { BrightnessSlider } from "./brightness-slider";

const ObservedStory = (args: Parameters<typeof BrightnessSlider>[0]) => {
  const entity = useObservedEntity(args.entity) ?? args.entity;
  return <BrightnessSlider {...args} entity={entity} />;
};

const unobserved = fixtureEntity(13, { state: null });

const meta = {
  title: "Components/Controls/BrightnessSlider",
  component: BrightnessSlider,
  tags: ["ai-generated"],
  args: { entity: fixtureEntity(13), label: "Hallway lamp brightness" },
  render: ObservedStory,
  parameters: {
    docs: {
      description: {
        component:
          "A light's brightness from 1 to 100 %. A drag sends once on release and keyboard steps send after they settle. Only the power switch turns a light off.",
      },
    },
  },
} satisfies Meta<typeof BrightnessSlider>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Observed: Story = {
  play: async ({ canvas }) => {
    await expect(canvas.getByText("64 %")).toBeVisible();
    await expect(
      canvas.getByRole("slider", { name: "Hallway lamp brightness" })
    ).toHaveAttribute("aria-valuetext", "64 %");
  },
};
export const SetBrightness: Story = {
  play: async ({ canvas }) => {
    const slider = canvas.getByRole("slider");
    await fireEvent.keyDown(slider, { key: "ArrowRight" });
    await fireEvent.focusOut(slider);
    await waitFor(() =>
      expect(canvas.getByRole("group")).not.toHaveAttribute("aria-busy", "true")
    );
    await expect(slider).toHaveAttribute("aria-valuetext", "65 %");
  },
};
/** An input change shows at once and sends one Command after it settles. */
export const SettledChange: Story = {
  play: async ({ args, canvas, msw, userEvent }) => {
    const slider = canvas.getByRole("slider");
    let refreshed = false;
    const expected = { operation: "set", parameters: { value: 65 } };
    await withPendingCommand(msw, args.entity.id, expected, {
      pending: async () => {
        slider.focus();
        await expect(canvas.getByRole("group")).toHaveStyle({
          outlineOffset: "3px",
        });
        await userEvent.keyboard("{ArrowRight}{ArrowRight}{ArrowLeft}");
        await expect(slider).toHaveAttribute("aria-valuetext", "65 %");
        await expect(
          await canvas.findByText("Setting brightness to 65 %…")
        ).toBeVisible();
        await expect(canvas.getByRole("group")).toHaveAttribute(
          "aria-busy",
          "true"
        );
        msw.use(
          http.get(`/v1/entities/${args.entity.id}`, () => {
            refreshed = true;
          })
        );
      },
      settled: async () => {
        await waitFor(() => {
          expect(refreshed).toBe(true);
          expect(canvas.getByRole("group")).not.toHaveAttribute(
            "aria-busy",
            "true"
          );
          expect(slider).toHaveAttribute("aria-valuetext", "65 %");
          expect(canvas.queryByText(/^Setting brightness/u)).toBeNull();
        });
      },
    });
  },
};
export const NeverObserved: Story = {
  args: { entity: unobserved },
  parameters: coreFixture({ entities: [unobserved] }),
  play: async ({ canvas }) => {
    await expect(canvas.getByRole("slider")).toHaveAttribute(
      "aria-valuetext",
      "No value"
    );
  },
};

export const MinimumFromUnknown: Story = {
  args: { entity: unobserved },
  parameters: coreFixture({ entities: [unobserved] }),
  play: async ({ args, canvas, msw, userEvent }) => {
    const slider = canvas.getByRole("slider");
    const group = canvas.getByRole("group");
    const track = slider.closest('[data-slot="slider-track"]');
    if (!track) {
      throw new Error("Missing brightness track");
    }
    const { left, top } = track.getBoundingClientRect();
    await withPendingCommand(
      msw,
      args.entity.id,
      { operation: "set", parameters: { value: 1 } },
      {
        pending: async () => {
          await userEvent.pointer({
            target: track,
            coords: { clientX: left, clientY: top + 32 },
            keys: "[MouseLeft]",
          });
          await expect(
            await canvas.findByText("Setting brightness to 1 %…")
          ).toBeVisible();
        },
        settled: async () => {
          await waitFor(() => {
            expect(group).not.toHaveAttribute("aria-busy", "true");
            expect(slider).toHaveAttribute("aria-valuetext", "1 %");
          });
        },
      }
    );
  },
};

export const MotionRefuse: Story = {
  name: "Motion · Rejected brightness",
  tags: ["motion"],
  play: async ({ args, canvas, msw }) => {
    const slider = canvas.getByRole("slider");
    await withPendingCommand(
      msw,
      args.entity.id,
      { operation: "set", parameters: { value: 65 } },
      {
        outcome: "reject",
        pending: async () => {
          await fireEvent.keyDown(slider, { key: "ArrowRight" });
          await fireEvent.focusOut(slider);
          await expect(
            await canvas.findByText("Setting brightness to 65 %…")
          ).toBeVisible();
        },
        settled: async () => {
          await expect(await canvas.findByRole("alert")).toHaveTextContent(
            "The light rejected the change."
          );
          await expect(slider).toHaveAttribute("aria-valuetext", "64 %");
        },
      }
    );
  },
};
export const FirstObservation: Story = {
  args: { entity: unobserved },
  parameters: coreFixture({ entities: [unobserved] }),
  play: async ({ args, canvas, msw, userEvent }) => {
    const slider = canvas.getByRole("slider");
    const group = canvas.getByRole("group");
    await expect(slider).toHaveAttribute("aria-valuetext", "No value");
    await withPendingCommand(
      msw,
      args.entity.id,
      { operation: "set", parameters: { value: 21 } },
      {
        pending: async () => {
          slider.focus();
          await userEvent.keyboard("{PageDown}");
          await expect(slider).toHaveAttribute("aria-valuetext", "No value");
          await userEvent.keyboard("{PageUp}");
          await expect(slider).toHaveAttribute("aria-valuetext", "11 %");
          await userEvent.keyboard("{Shift>}{ArrowRight}{/Shift}");
          await expect(slider).toHaveAttribute("aria-valuetext", "21 %");
          await expect(group).not.toHaveAttribute("aria-busy", "true");
          await userEvent.tab();
          await expect(group).toHaveAttribute("aria-busy", "true");
        },
        settled: async () => {
          await waitFor(() => {
            expect(group).not.toHaveAttribute("aria-busy", "true");
            expect(slider).toHaveAttribute("aria-valuetext", "21 %");
          });
        },
      }
    );
  },
};
export const Disabled: Story = {
  args: { entity: fixtureEntity(13, { enabled: false }) },
  play: async ({ canvas }) => {
    await expect(canvas.getByRole("slider")).toBeDisabled();
    await expect(canvas.getByRole("group")).toHaveStyle({ opacity: "0.5" });
  },
};
