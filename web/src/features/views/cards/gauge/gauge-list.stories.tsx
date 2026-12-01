import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, userEvent, waitFor } from "storybook/test";

import { entityId } from "../../../../../.storybook/fixtures";
import { entityScenario } from "../../../../../.storybook/msw-handlers";
import {
  expectNoHorizontalOverflow,
  watchHeight,
} from "../../../../../.storybook/play";
import { BoundGaugeList } from "./gauge-list";

const meta = {
  title: "Components/Cards/GaugeList",
  component: BoundGaugeList,
  tags: ["ai-generated"],
  args: {
    title: "Allergy forecast",
    rows: [
      {
        label: "Tree",
        source: {
          kind: "entity-state",
          entity_id: entityId(701),
          entity_type: "hearth.numericsensor/v1",
        },
      },
      {
        label: "Grass",
        source: {
          kind: "entity-state",
          entity_id: entityId(702),
          entity_type: "hearth.numericsensor/v1",
        },
      },
      {
        label: "Ragweed",
        source: {
          kind: "entity-state",
          entity_id: entityId(703),
          entity_type: "hearth.numericsensor/v1",
        },
      },
      {
        label: "Air quality",
        source: {
          kind: "entity-state",
          entity_id: entityId(704),
          entity_type: "hearth.numericsensor/v1",
        },
      },
    ],
  },
  parameters: {
    docs: {
      description: {
        component:
          "Several scaled readings in one card, two columns from a 460px content width. Each row is three fixed lines, so the card's height depends only on its width and its row count. Every band up to the current one fills in its own tone, so the longest bar is the worst row.",
      },
    },
  },
} satisfies Meta<typeof BoundGaugeList>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Allergies: Story = {
  play: async ({ canvas }) => {
    // Each row reads its own Entity, so wait for every row it checks.
    await expect(await canvas.findByText("Very high")).toBeVisible();
    await expect(
      await canvas.findByText("Unhealthy for sensitive groups")
    ).toBeVisible();
    await expect(
      canvas.getAllByRole("button", { name: /scale\. Use the arrow keys/u })
    ).toHaveLength(4);
  },
};
/** Continuous and category scales mix; a tick marks each continuous value. */
export const MixedScales: Story = {
  args: {
    title: "Outside",
    rows: [
      {
        label: "Air quality index",
        source: {
          kind: "entity-state",
          entity_id: entityId(705),
          entity_type: "hearth.numericsensor/v1",
        },
      },
      {
        label: "UV",
        source: {
          kind: "entity-state",
          entity_id: entityId(706),
          entity_type: "hearth.numericsensor/v1",
        },
      },
      {
        label: "Tree pollen",
        source: {
          kind: "entity-state",
          entity_id: entityId(701),
          entity_type: "hearth.numericsensor/v1",
        },
      },
      {
        label: "Bedroom PM2.5",
        source: {
          kind: "entity-state",
          entity_id: entityId(708),
          entity_type: "hearth.numericsensor/v1",
        },
      },
    ],
  },
  play: async ({ canvas }) => {
    // Each row reads its own Entity, so wait for every row it checks.
    await expect(await canvas.findByText("112")).toBeVisible();
    await expect(await canvas.findByText("6.2 µg/m³")).toBeVisible();
  },
};
export const OneUnavailable: Story = {
  beforeEach: ({ msw }) => {
    msw.use(entityScenario(702, "unavailable"));
  },
  play: async ({ canvas }) => {
    await expect(await canvas.findByText("Unavailable")).toBeVisible();
    await expect(await canvas.findByText("Very high")).toBeVisible();
  },
};
export const OneLoading: Story = {
  beforeEach: ({ msw }) => {
    msw.use(entityScenario(703, "loading"));
  },
  play: async ({ canvas }) => {
    await expect(await canvas.findByText("Loading…")).toBeVisible();
    await expect(await canvas.findByText("Very high")).toBeVisible();
  },
};
export const OneNeverObserved: Story = {
  beforeEach: ({ msw }) => {
    msw.use(entityScenario(704, "unobserved"));
  },
  play: async ({ canvas }) => {
    await expect(await canvas.findByText("Never observed")).toBeVisible();
  },
};
/** One column below a 460px content width, and no horizontal scrolling. */
export const Phone: Story = {
  globals: { viewport: { value: "phone", isRotated: false } },
  play: async ({ canvas, canvasElement }) => {
    await expect(await canvas.findByText("Very high")).toBeVisible();
    await expectNoHorizontalOverflow(canvasElement);
  },
};

/** Opening a band's tooltip floats over the card without changing its height. */
export const ReadABand: Story = {
  play: async ({ canvas }) => {
    const card = await canvas.findByRole("article", {
      name: "Allergy forecast",
    });
    await expect(await canvas.findByText("Very high")).toBeVisible();
    await watchHeight(card, async () => {
      const bar = canvas.getByRole("button", {
        name: "Tree scale. Use the arrow keys to read each band.",
      });
      bar.focus();
      await userEvent.keyboard("{ArrowRight}");
      await waitFor(() =>
        expect(card.ownerDocument.body).toHaveTextContent("Extreme")
      );
      await userEvent.keyboard("{Escape}");
    });
  },
};
