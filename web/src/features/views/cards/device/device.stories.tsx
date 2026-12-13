import type { Meta, StoryObj } from "@storybook/react-vite";
import { http, HttpResponse } from "msw";
import { expect, waitFor, within } from "storybook/test";

import { deviceId, entityId } from "../../../../../.storybook/fixtures";
import { coreFixture } from "../../../../../.storybook/msw-handlers";
import {
  expectNoHorizontalOverflow,
  watchHeight,
} from "../../../../../.storybook/play";
import { BoundDevice } from "./device";

const meta = {
  title: "Components/Cards/Device",
  component: BoundDevice,
  tags: ["ai-generated"],
  args: {
    label: "Hallway lamp",
    device: { kind: "device", device_id: deviceId(2) },
  },
  parameters: {
    docs: {
      description: {
        component:
          "A capability-derived device card. A lamp combines one power Entity, one brightness Entity, and supported color controls.",
      },
    },
  },
} satisfies Meta<typeof BoundDevice>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Lamp: Story = {
  play: async ({ canvas }) => {
    await expect(await canvas.findByRole("switch")).toHaveAttribute(
      "aria-checked",
      "true"
    );
  },
};
export const NarrowLampFailure: Story = {
  name: "Motion · Light failure status",
  tags: ["motion"],
  decorators: [
    (Story) => (
      <div className="w-[248px]">
        <Story />
      </div>
    ),
  ],
  parameters: coreFixture({
    entities: (entity) => {
      const color = entity(12);
      color.support.operations = {};
      return [color];
    },
  }),
  beforeEach: ({ msw }) => {
    msw.use(
      http.post(`/v1/entities/${entityId(14)}/commands`, () =>
        HttpResponse.json({ detail: "Unreachable" }, { status: 503 })
      )
    );
  },
  play: async ({ canvas, userEvent }) => {
    const power = await canvas.findByRole("switch");
    await canvas.findByRole("slider");
    await canvas.findByText(/Hue 210.*Saturation 64/u);
    await watchHeight(canvas.getByRole("article"), async () => {
      await userEvent.click(power);
      await expect(await canvas.findByRole("alert")).toHaveTextContent(
        "Couldn't reach the light. Its adapter or the light is offline."
      );
    });
  },
};
/** Adjusting color in the top layer keeps the lamp card at its original height. */
export const AdjustColor: Story = {
  play: async ({ canvas, userEvent }) => {
    const adjust = await canvas.findByRole("button", { name: /Adjust color/u });
    const card = canvas.getByRole("article");
    await watchHeight(card, async () => {
      await userEvent.click(adjust);
      const panel = await within(card).findByRole("dialog", {
        name: "Light color",
      });
      await expect(panel.matches(":popover-open")).toBeTruthy();
      await expect(panel).toHaveAttribute("data-presentation", "popover");
      await expect(panel).not.toHaveAttribute("aria-modal", "true");
      const picker = within(panel);
      await expect(
        picker.getByRole("heading", { name: "Light color" })
      ).toBeVisible();
      await userEvent.clear(picker.getByRole("textbox", { name: "Hex" }));
      await userEvent.type(
        picker.getByRole("textbox", { name: "Hex" }),
        "#ff0000"
      );
      await userEvent.click(picker.getByRole("button", { name: "Set hex" }));
      await waitFor(() =>
        expect(picker.getByRole("textbox", { name: "Hex" })).toHaveValue(
          "#FF0000"
        )
      );
      await expect(
        await within(card).findByText(/Hue 0.*Saturation 100/u, {
          selector: '[data-slot="light-detail"] span',
        })
      ).toBeVisible();
      await expect(canvas.queryByRole("alert")).not.toBeInTheDocument();
    });
  },
};
export const PhoneColorSheet: Story = {
  globals: { viewport: { value: "phone", isRotated: false } },
  play: async ({ canvas, canvasElement, userEvent }) => {
    const adjust = await canvas.findByRole("button", { name: /Adjust color/u });
    const card = canvas.getByRole("article");
    await watchHeight(card, async () => {
      await userEvent.click(adjust);
      const panel = await within(card).findByRole("dialog", {
        name: "Light color",
      });
      await expect(panel.closest(":popover-open")).toBeInTheDocument();
      await expect(panel).toBeVisible();
      await expect(panel).toHaveAttribute("data-presentation", "sheet");
      await expect(panel).toHaveAttribute("aria-modal", "true");
      await userEvent.click(
        within(panel).getByRole("button", { name: "Close color picker" })
      );
      await waitFor(() => expect(panel).not.toBeInTheDocument());
      await waitFor(() => expect(adjust).toHaveFocus());
    });
    await expectNoHorizontalOverflow(canvasElement);
  },
};
export const ColorModeUnavailable: Story = {
  parameters: coreFixture({
    entities: (entity) => {
      const mode = entity(11);
      mode.availability.status = "unavailable";
      return [mode];
    },
  }),
  play: async ({ canvas }) => {
    await expect(await canvas.findByText("Unavailable")).toBeVisible();
    await expect(canvas.getByText("Lamp color mode")).toBeVisible();
  },
};
export const AdditionalReadingsTruncated: Story = {
  parameters: coreFixture({
    entities: (entity) =>
      Array.from({ length: 13 }, (_, index) => ({
        ...entity(6),
        id: entityId(500 + index),
        device_id: deviceId(2),
        name: `Circuit ${index + 1}`,
      })),
  }),
  play: async ({ canvas }) => {
    await expect(
      await canvas.findByText(
        "Showing 12 of 13 readings. Open Source for every Entity."
      )
    ).toBeVisible();
  },
};
