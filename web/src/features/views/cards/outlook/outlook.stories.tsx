import type { Meta, StoryObj } from "@storybook/react-vite";
import { useState } from "react";
import { expect, waitFor } from "storybook/test";

import {
  allergyOutlookSeries,
  entityId,
  fixtureNow,
  observedAt,
  outlookEntity,
  usAqiBands,
  whoUvBands,
} from "../../../../../.storybook/fixtures";
import type { OutlookSeriesFixture } from "../../../../../.storybook/fixtures";
import {
  createCoreHandlers,
  entityScenario,
} from "../../../../../.storybook/msw-handlers";
import {
  expectNoHorizontalOverflow,
  watchHeight,
} from "../../../../../.storybook/play";
import { Button } from "../../../../components/button";
import type { OutlookReading } from "../../bindings/outlook";
import { localDate } from "../forecast/upcoming";
import { BoundOutlook, Outlook } from "./outlook";

const airSeries: OutlookSeriesFixture[] = [
  {
    key: "aqi",
    name: "AQI",
    scale: { kind: "continuous", standard: "us_aqi", bands: usAqiBands },
    maximum: 500,
    values: [42, 68, 134, 156, 88],
  },
  {
    key: "uv",
    name: "UV Index",
    scale: { kind: "continuous", standard: "who_uv", bands: whoUvBands },
    maximum: 15,
    values: [5, 7, 9, 8, 4],
  },
];

const calmSeries: OutlookSeriesFixture[] = allergyOutlookSeries.map(
  (series) => ({
    ...series,
    values: [1, 1, 1, 1, 1],
    ...(series.counts ? { counts: [6, 9, 11, 8, 4] } : {}),
  })
);

/** The type's limits: eight series over eight days, mixing scale kinds. */
const fullSeries: OutlookSeriesFixture[] = [
  ...allergyOutlookSeries.map((series, index) => ({
    ...series,
    values: [...series.values, 1, 2, [3, 2, 4, 2, 2][index]],
    ...(series.counts
      ? {
          counts: [
            ...series.counts,
            9 + index,
            40 + index * 7,
            104 - index * 20,
          ],
        }
      : {}),
  })),
  { ...airSeries[0], values: [42, 68, 134, 156, 88, 47, 61, 95] },
  { ...airSeries[1], values: [5, 7, 9, 8, 4, 2, 6, 7] },
  {
    key: "heat_risk",
    name: "Heat Risk",
    scale: {
      kind: "category",
      bands: [
        { from: 0, words: "Little to none", concern: "normal" },
        { from: 1, words: "Minor", concern: "elevated" },
        { from: 2, words: "Moderate", concern: "elevated" },
        { from: 3, words: "Major", concern: "high" },
        { from: 4, words: "Extreme", concern: "high" },
      ],
    },
    values: [0, 1, 2, 3, 1, 0, 0, 1],
  },
];

const meta = {
  title: "Components/Cards/Outlook",
  component: BoundOutlook,
  tags: ["ai-generated"],
  args: {
    label: "Allergy outlook",
    source: {
      kind: "entity-state",
      entity_id: entityId(801),
      entity_type: "hearth.dailyoutlook/v1",
    },
  },
  decorators: [
    // The preview sets its own max width on the story's root element, so the
    // card's width needs an element of its own inside that root.
    (Story) => (
      <div>
        <div className="max-w-[560px]">
          <Story />
        </div>
      </div>
    ),
  ],
} satisfies Meta<typeof BoundOutlook>;
export default meta;
type Story = StoryObj<typeof meta>;

const marks = (canvasElement: HTMLElement) =>
  canvasElement.querySelectorAll('[data-slot="outlook-mark"][data-marked]');

/** Opens on today; every day has an elevated or high series, so every tab is underlined. */
export const Allergy: Story = {
  play: async ({ canvas, canvasElement }) => {
    await expect(
      await canvas.findByRole("tab", { name: /^Today/u })
    ).toHaveAttribute("aria-selected", "true");
    await expect(
      canvas.getByRole("button", {
        name: /^Peaks Wed.* · Ragweed Pollen Extreme$/u,
      })
    ).toBeVisible();
    await expect(
      canvas.getByRole("button", { name: /^Ragweed Pollen ?, Today: High/u })
    ).toBeVisible();
    await expect(marks(canvasElement)).toHaveLength(5);
  },
};

/** Continuous scales: the bar adds a tick where the value sits in its band. */
export const AirQualityAndUv: Story = {
  args: { label: "Air and sun outlook" },
  beforeEach: ({ msw }) => {
    msw.use(
      ...createCoreHandlers([
        outlookEntity(801, "Air and sun outlook", airSeries),
      ])
    );
  },
  play: async ({ canvas }) => {
    await expect(
      await canvas.findByRole("button", {
        name: /^Peaks Wed.* · UV Index Very high$/u,
      })
    ).toBeVisible();
    await expect(
      canvas.getByRole("button", { name: /^AQI ?, Today: Good/u })
    ).toHaveTextContent("42");
  },
};

/** Nothing elevated: no tab is underlined, and the peak line is plain text. */
export const CalmWeek: Story = {
  beforeEach: ({ msw }) => {
    msw.use(
      ...createCoreHandlers([outlookEntity(801, "Allergy outlook", calmSeries)])
    );
  },
  play: async ({ canvas, canvasElement }) => {
    await expect(await canvas.findByText("No elevated days")).toBeVisible();
    await expect(marks(canvasElement)).toHaveLength(0);
    await expect(
      canvas.queryByRole("button", { name: /^Peaks/u })
    ).not.toBeInTheDocument();
  },
};

/** `series` picks and orders the rows; the peak and underlines follow the shown rows only. */
export const SeriesSubset: Story = {
  args: { series: ["air_quality", "tree_pollen"] },
  play: async ({ canvas, canvasElement }) => {
    await expect(
      await canvas.findByRole("button", {
        name: /^Peaks Wed.* · Tree Pollen High$/u,
      })
    ).toBeVisible();
    const rows = canvasElement.querySelectorAll('[data-slot="outlook-row"]');
    await expect(rows).toHaveLength(2);
    await expect(rows[0]).toHaveTextContent("Air Quality");
  },
};

/** A configured series the Entity no longer declares keeps its row and says so. */
export const MissingSeries: Story = {
  args: { series: ["ragweed_pollen", "birch_pollen"] },
  play: async ({ canvas }) => {
    await expect(await canvas.findByText("Not in this forecast")).toBeVisible();
    await expect(canvas.getByText("birch_pollen")).toBeVisible();
  },
};

/** Arrow keys step over a series the Entity no longer declares. */
export const KeyboardPastMissingSeries: Story = {
  args: { series: ["tree_pollen", "birch_pollen", "ragweed_pollen"] },
  play: async ({ canvas, userEvent }) => {
    const tree = await canvas.findByRole("button", { name: /^Tree Pollen/u });
    await expect(canvas.getByText("Not in this forecast")).toBeVisible();
    tree.focus();
    await userEvent.keyboard("{ArrowDown}");
    const ragweed = canvas.getByRole("button", { name: /^Ragweed Pollen/u });
    await expect(ragweed).toHaveFocus();
    await userEvent.keyboard("{ArrowUp}");
    await expect(tree).toHaveFocus();
  },
};

export const EightByEight: Story = {
  args: { label: "Outdoor outlook" },
  beforeEach: ({ msw }) => {
    msw.use(
      ...createCoreHandlers([outlookEntity(801, "Outdoor outlook", fullSeries)])
    );
  },
  play: async ({ canvas, canvasElement }) => {
    await expect(await canvas.findAllByRole("tab")).toHaveLength(8);
    await expect(
      canvasElement.querySelectorAll('[data-slot="outlook-row"]')
    ).toHaveLength(8);
  },
};

/** `periods` limits the upcoming days. */
export const ThreeDays: Story = {
  args: { periods: 3 },
  play: async ({ canvas }) => {
    await expect(await canvas.findAllByRole("tab")).toHaveLength(3);
  },
};

/** The last outlook stays, dimmed: gray underlines, bars, and words. */
export const Unavailable: Story = {
  beforeEach: ({ msw }) => {
    msw.use(entityScenario(801, "unavailable"));
  },
  play: async ({ canvas, canvasElement }) => {
    await expect(await canvas.findByText("Unavailable")).toBeVisible();
    await expect(
      await canvas.findByRole("tab", { name: /^Today/u })
    ).toBeVisible();
    await expect(
      canvasElement.querySelector('[data-slot="outlook-body"]')
    ).toHaveAttribute("data-value", "dimmed");
  },
};

export const NeverObserved: Story = {
  beforeEach: ({ msw }) => {
    msw.use(entityScenario(801, "unobserved"));
  },
  play: async ({ canvas }) => {
    await expect(await canvas.findByText("Never observed")).toBeVisible();
  },
};

export const Loading: Story = {
  beforeEach: ({ msw }) => {
    msw.use(entityScenario(801, "loading"));
  },
  play: async ({ canvas }) => {
    await expect(await canvas.findByText("Loading…")).toBeVisible();
  },
};

/** Five days fit a 320px viewport without scrolling the tabs or the page. */
export const Phone: Story = {
  globals: { viewport: { value: "smallPhone", isRotated: false } },
  play: async ({ canvas, canvasElement }) => {
    const tabs = await canvas.findByRole("tablist");
    await expect(tabs.scrollWidth).toBeLessThanOrEqual(tabs.clientWidth);
    await expectNoHorizontalOverflow(canvasElement);
  },
};

/** More days than fit scroll inside the tablist, never the page. */
export const PhoneEightDays: Story = {
  ...EightByEight,
  globals: { viewport: { value: "smallPhone", isRotated: false } },
  play: async ({ canvas, canvasElement, userEvent }) => {
    const tabs = await canvas.findByRole("tablist");
    await expect(tabs.scrollWidth).toBeGreaterThan(tabs.clientWidth);
    await expectNoHorizontalOverflow(canvasElement);
    // The selected day scrolls into view.
    await userEvent.click(canvas.getByRole("tab", { name: /^Today/u }));
    await userEvent.keyboard("{End}");
    const last = canvas.getAllByRole("tab").at(-1) as HTMLElement;
    await expect(last).toHaveAttribute("aria-selected", "true");
    await waitFor(() =>
      expect(last.getBoundingClientRect().right).toBeLessThanOrEqual(
        tabs.getBoundingClientRect().right + 1
      )
    );
  },
};

/**
 * The arrow keys (wrapping), Home, and End move between days and select as they go. The
 * arrow keys also step through the series rows, each read in a tooltip that
 * Escape closes.
 */
export const Keyboard: Story = {
  play: async ({ canvas, canvasElement, userEvent }) => {
    const card = await canvas.findByRole("article", {
      name: "Allergy outlook",
    });
    const today = await canvas.findByRole("tab", { name: /^Today/u });
    const { body } = canvasElement.ownerDocument;
    const tooltip = () => body.querySelector('[data-slot="outlook-tooltip"]');
    await watchHeight(card, async () => {
      today.focus();
      await userEvent.keyboard("{ArrowRight}");
      const tuesday = canvas.getByRole("tab", { name: /^Tue/u });
      await expect(tuesday).toHaveFocus();
      await expect(tuesday).toHaveAttribute("aria-selected", "true");
      await expect(
        canvas.getByRole("tabpanel", { name: /^Tue/u })
      ).toHaveTextContent("Tuesday, Nov 10");
      await userEvent.keyboard("{End}");
      await expect(canvas.getByRole("tab", { name: /^Fri/u })).toHaveFocus();
      await userEvent.keyboard("{Home}");
      await expect(today).toHaveFocus();
      // The arrow keys wrap between the first and last day.
      await userEvent.keyboard("{ArrowLeft}");
      await expect(canvas.getByRole("tab", { name: /^Fri/u })).toHaveFocus();
      await userEvent.keyboard("{ArrowRight}");
      await expect(today).toHaveFocus();
      await userEvent.keyboard("{ArrowRight}{ArrowRight}");
      // Past the tabs and the peak line, the rows are one stop.
      await userEvent.tab();
      await userEvent.tab();
      await expect(
        canvas.getByRole("button", { name: /^Tree Pollen ?, Wednesday: High/u })
      ).toHaveFocus();
      await userEvent.keyboard("{ArrowDown}{ArrowDown}");
      await expect(
        canvas.getByRole("button", {
          name: /^Ragweed Pollen ?, Wednesday: Extreme/u,
        })
      ).toHaveFocus();
      await expect(tooltip()).toHaveTextContent("Level 5 of 5");
      await expect(tooltip()).toHaveTextContent("Count 930 /m³");
      await userEvent.keyboard("{Escape}");
      await expect(tooltip()).toBeNull();
    });
  },
};

/** The peak line selects the peak day without moving the card. */
export const JumpToPeak: Story = {
  play: async ({ canvas, userEvent }) => {
    const card = await canvas.findByRole("article", {
      name: "Allergy outlook",
    });
    const peak = await canvas.findByRole("button", { name: /^Peaks/u });
    await watchHeight(card, async () => {
      await userEvent.click(peak);
      await expect(canvas.getByRole("tab", { name: /^Wed/u })).toHaveAttribute(
        "aria-selected",
        "true"
      );
      await expect(
        canvas.getByRole("button", {
          name: /^Ragweed Pollen ?, Wednesday: Extreme/u,
        })
      ).toBeVisible();
      // Thursday has no mold cell.
      await userEvent.click(canvas.getByRole("tab", { name: /^Thu/u }));
      await expect(
        canvas.getByRole("button", { name: /^Mold ?, Thursday: No forecast/u })
      ).toBeVisible();
    });
  },
};

/** The fixture series as the reading `useOutlook` returns. */
const readingOf = (
  items: OutlookSeriesFixture[],
  observed_at: string
): OutlookReading => ({
  series: items.map((item) => ({
    key: item.key,
    name: item.name,
    ...(item.counts ? { detailName: "Count" } : {}),
  })),
  periods: Array.from({ length: 5 }, (_, index) => {
    const date = new Date(fixtureNow);
    date.setDate(date.getDate() + index);
    return {
      date: localDate(date.getTime()),
      cells: Object.fromEntries(
        items.flatMap((item) => {
          const value = item.values[index];
          const count = item.counts?.[index];
          return value === null || value === undefined
            ? []
            : [
                [
                  item.key,
                  {
                    value,
                    quantity: {
                      unit: "1",
                      label: "",
                      fraction_digits: 0,
                      scale: item.scale,
                    },
                    ...(count === null || count === undefined
                      ? {}
                      : {
                          detail: {
                            value: count,
                            quantity: {
                              unit: "/m³",
                              label: "/m³",
                              fraction_digits: 0,
                            },
                          },
                        }),
                  },
                ],
              ];
        })
      ),
    };
  }),
  observed_at,
});

const AfterglowSample = () => {
  const [sample, setSample] = useState(0);
  const items = allergyOutlookSeries.map((series) =>
    series.key === "grass_pollen" && sample > 0
      ? { ...series, values: [3, 1, 2, 1, 1] }
      : series
  );
  return (
    <div className="grid justify-items-start gap-3">
      <div className="w-full">
        <Outlook
          label="Allergy outlook"
          resource={{
            status: "ready",
            metadata: {
              id: entityId(801),
              label: "Allergy outlook",
              availability: "available",
              enabled: true,
            },
            data: readingOf(
              items,
              new Date(
                Date.parse(observedAt) + sample * 3 * 60_000
              ).toISOString()
            ),
          }}
        />
      </div>
      <Button variant="outline" onClick={() => setSample(1)}>
        New outlook
      </Button>
    </div>
  );
};

/** A refresh that changes a shown band after the whole outlook held still for two minutes lights the afterglow dot. */
export const MotionAfterglow: Story = {
  name: "Motion · Afterglow",
  tags: ["motion"],
  render: () => <AfterglowSample />,
  play: async ({ canvas, userEvent }) => {
    const card = canvas.getByRole("article", { name: "Allergy outlook" });
    await expect(card.querySelector('[data-slot="card-arrival"]')).toBeNull();
    await watchHeight(card, async () => {
      await userEvent.click(
        canvas.getByRole("button", { name: "New outlook" })
      );
      await expect(
        card.querySelector('[data-slot="card-arrival"]')
      ).toBeInTheDocument();
      await expect(
        canvas.getByRole("button", { name: /^Grass Pollen ?, Today: High/u })
      ).toBeVisible();
    });
  },
};
