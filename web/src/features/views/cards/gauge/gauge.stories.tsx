import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, fireEvent, waitFor, within } from "storybook/test";

import { entityId } from "../../../../../.storybook/fixtures";
import { entityScenario } from "../../../../../.storybook/msw-handlers";
import { watchHeight } from "../../../../../.storybook/play";
import { BoundGauge } from "./gauge";

const meta = {
  title: "Components/Cards/Gauge",
  component: BoundGauge,
  tags: ["ai-generated"],
  args: {
    label: "Tree pollen",
    source: {
      kind: "entity-state",
      entity_id: entityId(701),
      entity_type: "hearth.numericsensor/v1",
    },
  },
  parameters: {
    docs: {
      description: {
        component:
          "One numeric reading drawn as the banded scale its Entity declares: pollen and mold levels, air quality, UV, soil moisture. Every band has an equal share of the bar, the current band is solid, and a continuous value adds a tick. Hover, tap, or focus the bar and use the arrow keys to read each band. Every slot has a fixed height, so the card never changes height with its words or status.",
      },
    },
  },
} satisfies Meta<typeof BoundGauge>;
export default meta;
type Story = StoryObj<typeof meta>;

/** A category scale: the level sits at the centre of its band. */
export const Category: Story = {
  play: async ({ canvas }) => {
    await expect(await canvas.findByText("Very high")).toBeVisible();
    await expect(canvas.getByText("Level 4 of 5")).toBeVisible();
  },
};
/** The longest provider words clamp to two lines and are in full in the title. */
export const LongWords: Story = {
  args: {
    label: "Air quality",
    source: {
      kind: "entity-state",
      entity_id: entityId(704),
      entity_type: "hearth.numericsensor/v1",
    },
  },
  play: async ({ canvas }) => {
    const words = await canvas.findByText("Unhealthy for sensitive groups");
    await expect(words).toHaveAttribute(
      "title",
      "Unhealthy for sensitive groups"
    );
    await expect(canvas.getByText("Level 3 of 6")).toBeVisible();
  },
};
/** A standard scale: Core expands us_aqi, and the value interpolates within its band. */
export const ContinuousStandard: Story = {
  args: {
    label: "Outdoor AQI",
    source: {
      kind: "entity-state",
      entity_id: entityId(705),
      entity_type: "hearth.numericsensor/v1",
    },
  },
  play: async ({ canvas }) => {
    await expect(
      await canvas.findByText("Unhealthy for sensitive groups")
    ).toBeVisible();
    await expect(canvas.getByText("112")).toBeVisible();
  },
};
export const UvIndex: Story = {
  args: {
    label: "UV index",
    source: {
      kind: "entity-state",
      entity_id: entityId(706),
      entity_type: "hearth.numericsensor/v1",
    },
  },
  play: async ({ canvas }) => {
    await expect(await canvas.findByText("High")).toBeVisible();
  },
};
/** A scale with no concern stays gray: soil is dry or wet, never alarming. */
export const NeutralScale: Story = {
  args: {
    label: "Tomato bed",
    source: {
      kind: "entity-state",
      entity_id: entityId(707),
      entity_type: "hearth.numericsensor/v1",
    },
  },
  play: async ({ canvas }) => {
    await expect(await canvas.findByText("Moist")).toBeVisible();
    await expect(canvas.getByText("38 %")).toBeVisible();
  },
};
/** The unit follows the reading when the scale is continuous. */
export const WithUnit: Story = {
  args: {
    label: "Bedroom PM2.5",
    source: {
      kind: "entity-state",
      entity_id: entityId(708),
      entity_type: "hearth.numericsensor/v1",
    },
  },
  play: async ({ canvas }) => {
    await expect(
      await canvas.findByText("Good", { selector: "p" })
    ).toBeVisible();
    await expect(canvas.getByText("6.2 µg/m³")).toBeVisible();
  },
};
/** An Entity that declares no scale still shows its value, and says so. */
export const NoScale: Story = {
  args: {
    label: "Electrical power",
    source: {
      kind: "entity-state",
      entity_id: entityId(6),
      entity_type: "hearth.numericsensor/v1",
    },
  },
  play: async ({ canvas }) => {
    await expect(
      await canvas.findByText("No scale for this reading")
    ).toBeVisible();
    await expect(canvas.getByText("7.9 W")).toBeVisible();
  },
};
export const Loading: Story = {
  beforeEach: ({ msw }) => {
    msw.use(entityScenario(701, "loading"));
  },
  play: async ({ canvas }) => {
    await expect(await canvas.findByText("Loading…")).toBeVisible();
    await expect(canvas.getByText("—")).toBeVisible();
  },
};
export const NeverObserved: Story = {
  beforeEach: ({ msw }) => {
    msw.use(entityScenario(701, "unobserved"));
  },
  play: async ({ canvas }) => {
    await expect(await canvas.findByText("Never observed")).toBeVisible();
  },
};
/** The last band stays visible in gray beside the availability status. */
export const Unavailable: Story = {
  beforeEach: ({ msw }) => {
    msw.use(entityScenario(701, "unavailable"));
  },
  play: async ({ canvas }) => {
    await expect(await canvas.findByText("Unavailable")).toBeVisible();
    await expect(canvas.getByText("Very high")).toBeVisible();
  },
};
export const ReadFailed: Story = {
  beforeEach: ({ msw }) => {
    msw.use(entityScenario(701, "error"));
  },
  play: async ({ canvas }) => {
    await expect(
      await canvas.findByTitle("Couldn't load this reading")
    ).toBeVisible();
  },
};

const source = (number: number) =>
  ({
    kind: "entity-state",
    entity_id: entityId(number),
    entity_type: "hearth.numericsensor/v1",
  }) as const;
const sources = [701, 705, 706, 707, 708, 704];

/** The 160px tile grid: the caption row drops out below a 200px content width. */
export const TileGrid: Story = {
  render: () => (
    <div
      className="grid gap-3"
      style={{ gridTemplateColumns: "repeat(3, 160px)", width: 504 }}
    >
      {sources.map((number) => (
        <BoundGauge key={number} source={source(number)} />
      ))}
    </div>
  ),
  play: async ({ canvas }) => {
    await expect(await canvas.findByText("Very high")).toBeVisible();
    const articles = await canvas.findAllByRole("article");
    const tops = new Set(
      articles.map((card) => card.getBoundingClientRect().top)
    );
    await expect(tops.size).toBe(2);
    await expect(
      articles.map((card) => card.getBoundingClientRect().width)
    ).toStrictEqual(articles.map(() => 160));
    await Promise.all(
      articles.map((card) =>
        expect(
          card.querySelector('[data-slot="gauge-caption"]')
        ).not.toBeVisible()
      )
    );
  },
};

/** Card height depends only on width: not on the words, the value, or the status. */
export const FixedHeight: Story = {
  beforeEach: ({ msw }) => {
    msw.use(entityScenario(702, "unavailable"), entityScenario(701, "loading"));
  },
  render: () => (
    <div
      className="grid items-start gap-3"
      style={{ gridTemplateColumns: "repeat(3, 248px)", width: 756 }}
    >
      <BoundGauge
        label="Short words"
        source={{
          kind: "entity-state",
          entity_id: entityId(703),
          entity_type: "hearth.numericsensor/v1",
        }}
      />
      <BoundGauge
        label="Long words"
        source={{
          kind: "entity-state",
          entity_id: entityId(704),
          entity_type: "hearth.numericsensor/v1",
        }}
      />
      <BoundGauge
        label="Dimmed"
        source={{
          kind: "entity-state",
          entity_id: entityId(702),
          entity_type: "hearth.numericsensor/v1",
        }}
      />
      <BoundGauge
        label="Pending"
        source={{
          kind: "entity-state",
          entity_id: entityId(701),
          entity_type: "hearth.numericsensor/v1",
        }}
      />
      <BoundGauge
        label="Continuous"
        source={{
          kind: "entity-state",
          entity_id: entityId(705),
          entity_type: "hearth.numericsensor/v1",
        }}
      />
      <BoundGauge
        label="No scale"
        source={{
          kind: "entity-state",
          entity_id: entityId(6),
          entity_type: "hearth.numericsensor/v1",
        }}
      />
    </div>
  ),
  play: async ({ canvas }) => {
    await expect(
      await canvas.findByText("Unhealthy for sensitive groups", {
        selector: "p",
      })
    ).toBeVisible();
    await expect(await canvas.findByText("Unavailable")).toBeVisible();
    await expect(await canvas.findByText("Loading…")).toBeVisible();
    await expect(
      await canvas.findByText("No scale for this reading")
    ).toBeVisible();
    const heights = canvas
      .getAllByRole("article")
      .map((card) => card.getBoundingClientRect().height);
    await expect(heights).toHaveLength(6);
    await expect(new Set(heights).size).toBe(1);
  },
};

/** Hover, tap, or focus the bar to read a band; the card never changes height. */
export const ReadABand: Story = {
  args: {
    label: "Outdoor AQI",
    source: {
      kind: "entity-state",
      entity_id: entityId(705),
      entity_type: "hearth.numericsensor/v1",
    },
  },
  play: async ({ canvas, canvasElement, userEvent }) => {
    const card = await canvas.findByRole("article", { name: "Outdoor AQI" });
    await expect(await canvas.findByText("112")).toBeVisible();
    const body = within(canvasElement.ownerDocument.body);
    await watchHeight(card, async () => {
      const bar = canvas.getByRole("button", {
        name: "Outdoor AQI scale. Use the arrow keys to read each band.",
      });
      const sourceButton = canvas.getByRole("button", { name: "Source" });
      sourceButton.focus();
      const box = bar.getBoundingClientRect();
      const tooltipBox = async (text: string) => {
        const tooltip = card.ownerDocument.querySelector(
          '[data-slot="gauge-tooltip"]'
        );
        if (!tooltip) {
          throw new Error("Expected a visible gauge reading");
        }
        await expect(tooltip).toBeVisible();
        await expect(tooltip).toHaveTextContent(text);
        return tooltip.getBoundingClientRect();
      };
      await userEvent.pointer({
        target: bar,
        coords: { clientX: box.left + 4, clientY: box.top + 4 },
      });
      await waitFor(() =>
        expect(body.getByRole("status")).toHaveTextContent("Good, 0–50")
      );
      await waitFor(async () => {
        const tip = await tooltipBox("Good");
        await expect(Math.abs(tip.left - box.left)).toBeLessThan(1);
      });
      await userEvent.keyboard("{Escape}");
      await expect(sourceButton).toHaveFocus();
      await expect(
        card.querySelector('[data-slot="gauge-tooltip"]')
      ).toBeNull();
      await expect(body.getByRole("status")).toBeEmptyDOMElement();
      await userEvent.pointer({
        target: bar,
        coords: { clientX: box.left + 5, clientY: box.top + 4 },
      });
      await waitFor(() =>
        expect(body.getByRole("status")).toHaveTextContent("Good, 0–50")
      );
      await userEvent.unhover(bar);
      await waitFor(() =>
        expect(body.getByRole("status")).toBeEmptyDOMElement()
      );
      bar.focus();
      await userEvent.keyboard("{ArrowRight}");
      await waitFor(() =>
        expect(body.getByRole("status")).toHaveTextContent("Unhealthy, 151–200")
      );
      await waitFor(async () => {
        const tip = await tooltipBox("151–200");
        const centre = box.left + (box.width * 3.5) / 6;
        await expect(Math.abs(tip.left + tip.width / 2 - centre)).toBeLessThan(
          1
        );
      });
      await userEvent.keyboard("{ArrowLeft}");
      await waitFor(() =>
        expect(body.getByRole("status")).toHaveTextContent(
          "Unhealthy for sensitive groups, 101–150, Now 112"
        )
      );
      await userEvent.keyboard("{Escape}");
      await waitFor(() =>
        expect(body.getByRole("status")).toBeEmptyDOMElement()
      );
      await userEvent.pointer({
        target: bar,
        keys: "[TouchA]",
        coords: { clientX: box.right - 4, clientY: box.top + 4 },
      });
      await waitFor(async () => {
        await expect(body.getByRole("status")).toHaveTextContent(
          "Hazardous, 301 and above"
        );
        const tip = await tooltipBox("Hazardous");
        await expect(Math.abs(tip.right - box.right)).toBeLessThan(1);
      });
      await expect(bar).toHaveFocus();
      const firstBand = bar.querySelector('[data-slot="gauge-band"]');
      if (!firstBand) {
        throw new Error("Expected a gauge band");
      }
      const tapFirst = () =>
        userEvent.pointer({
          target: firstBand,
          keys: "[TouchA]",
          coords: { clientX: box.left + 4, clientY: box.top + 4 },
        });
      await tapFirst();
      await waitFor(() => tooltipBox("Good"));
      // Keep focus and hover in place so only outside dismissal can close it.
      const touch = { pointerType: "touch", pointerId: 2, isPrimary: true };
      await expect(bar).toHaveFocus();
      await fireEvent.pointerDown(card, touch);
      await tooltipBox("Good");
      await fireEvent.pointerUp(card, touch);
      await fireEvent.click(card);
      await expect(bar).toHaveFocus();
      await waitFor(() =>
        expect(body.getByRole("status")).toBeEmptyDOMElement()
      );
      await tapFirst();
      await waitFor(() => tooltipBox("Good"));
      await fireEvent.scroll(card);
      await waitFor(() =>
        expect(body.getByRole("status")).toBeEmptyDOMElement()
      );
    });
  },
};
