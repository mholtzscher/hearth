import type { Meta, StoryObj } from "@storybook/react-vite";
import { delay, http, HttpResponse } from "msw";
import { expect, fireEvent, waitFor } from "storybook/test";

import { fixtureEntity } from "../../../../.storybook/fixtures";
import { createCoreHandlers } from "../../../../.storybook/msw-handlers";
import { useObservedEntity } from "../../../../.storybook/use-observed-entity";
import { BrightnessSlider } from "./brightness-slider";

const ObservedStory = (args: Parameters<typeof BrightnessSlider>[0]) => {
  const entity = useObservedEntity(args.entity) ?? args.entity;
  return <BrightnessSlider {...args} entity={entity} />;
};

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
    await expect(
      canvas.getByRole("slider", { name: "Hallway lamp brightness" })
    ).toHaveAttribute("aria-valuetext", "64 %");
  },
};
export const SetBrightness: Story = {
  play: async ({ canvas }) => {
    const slider = canvas.getByRole("slider");
    await fireEvent.change(slider, { target: { value: "65" } });
    await fireEvent.focusOut(slider);
    await waitFor(() =>
      expect(slider).not.toHaveAttribute("aria-busy", "true")
    );
    await expect(slider).toHaveAttribute("aria-valuetext", "65 %");
  },
};
/** An input change shows at once and sends one Command after it settles. */
export const SettledChange: Story = {
  play: async ({ args, canvas, msw }) => {
    const slider = canvas.getByRole("slider");
    const commands: unknown[] = [];
    let refreshed = false;
    const release = Promise.withResolvers<undefined>();
    const path = `/v1/entities/${args.entity.id}`;
    // Let the shared Core apply the Command after checking pending feedback.
    msw.use(
      http.post(`${path}/commands`, async ({ request }) => {
        commands.push(await request.clone().json());
        await release.promise;
      }),
      http.get(path, () => {
        refreshed = commands.length > 0;
      })
    );
    try {
      await fireEvent.change(slider, { target: { value: "66" } });
      await fireEvent.change(slider, { target: { value: "65" } });
      await expect(slider).toHaveAttribute("aria-valuetext", "65 %");
      await expect(
        await canvas.findByText("Setting brightness to 65 %…")
      ).toBeVisible();
      await waitFor(() => expect(commands).toHaveLength(1));
    } finally {
      release.resolve(undefined);
    }
    await waitFor(() => {
      expect(refreshed).toBe(true);
      expect(slider).not.toHaveAttribute("aria-busy", "true");
      expect(slider).toHaveAttribute("aria-valuetext", "65 %");
      expect(canvas.queryByText(/^Setting brightness/u)).toBeNull();
    });
    await expect(commands).toStrictEqual([
      { operation: "set", parameters: { value: 65 } },
    ]);
  },
};
export const NeverObserved: Story = {
  args: { entity: fixtureEntity(13, { state: null }) },
  beforeEach: ({ msw }) => {
    msw.use(...createCoreHandlers([fixtureEntity(13, { state: null })]));
  },
  play: async ({ canvas }) => {
    await expect(canvas.getByRole("slider")).toHaveAttribute(
      "aria-valuetext",
      "No value"
    );
  },
};

export const MotionRefuse: Story = {
  name: "Motion · Rejected brightness",
  tags: ["motion"],
  beforeEach: ({ msw }) => {
    msw.use(
      http.post("/v1/entities/:id/commands", async () => {
        await delay(450);
        return HttpResponse.json({ detail: "Rejected" }, { status: 502 });
      })
    );
  },
  play: async ({ canvas }) => {
    const slider = canvas.getByRole("slider");
    await fireEvent.change(slider, { target: { value: "65" } });
    await fireEvent.focusOut(slider);
    await expect(
      await canvas.findByText("Setting brightness to 65 %…")
    ).toBeVisible();
    await expect(await canvas.findByRole("alert")).toHaveTextContent(
      "The light rejected the change."
    );
    await expect(slider).toHaveAttribute("aria-valuetext", "64 %");
  },
};
export const FirstObservation: Story = {
  args: { entity: fixtureEntity(13, { state: null }) },
  beforeEach: ({ msw }) => {
    msw.use(...createCoreHandlers([fixtureEntity(13, { state: null })]));
  },
  play: async ({ canvas }) => {
    const slider = canvas.getByRole("slider");
    await expect(slider).toHaveAttribute("aria-valuetext", "No value");
    await fireEvent.change(slider, { target: { value: "40" } });
    await fireEvent.focusOut(slider);
    await waitFor(() => {
      expect(slider).not.toHaveAttribute("aria-busy", "true");
      expect(slider).toHaveAttribute("aria-valuetext", "40 %");
    });
  },
};
export const Disabled: Story = {
  args: { entity: fixtureEntity(13, { enabled: false }) },
  play: async ({ canvas }) => {
    await expect(canvas.getByRole("slider")).toBeDisabled();
  },
};
