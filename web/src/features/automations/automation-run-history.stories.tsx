import type { Meta, StoryObj } from "@storybook/react-vite";
import { useState } from "react";
import type { ComponentProps } from "react";
import { expect, fn, userEvent, waitFor } from "storybook/test";

import {
  goodnightLockFailedId as lockFailedId,
  goodnightWeek,
  hallwayFailedId,
  hallwayRunningId,
  hallwayWeek,
  historyEntries,
  historyEntityLabels,
  porchNights,
} from "../../../.storybook/automation-history-fixtures";
import { expectNoHorizontalOverflow } from "../../../.storybook/play";
import type { AutomationHistorySummary } from "../../api/types";
import { Button } from "../../components/button";
import { AutomationRunHistory } from "./automation-run-history";

const phone = { viewport: { value: "phone", isRotated: false } };

const withActivityEvidence = (
  summary: AutomationHistorySummary
): AutomationHistorySummary => {
  const entry = historyEntries.get(summary.id);
  if (summary.kind !== "run" || entry?.kind !== "run") {
    return summary;
  }
  const { run } = entry;
  const { started_at } = run;
  if (run.status === "running") {
    return { ...summary, started_at, context: "waiting" };
  }
  return {
    ...summary,
    started_at,
    completed_at: run.completed_at,
    ...(summary.id === lockFailedId ? { context: "command_failed" } : {}),
  };
};

const goodnightCounts = {
  all: 9,
  problems: 3,
  completed: 5,
  running: 1,
  skipped: 0,
};
const emptyCounts = {
  all: 0,
  problems: 0,
  completed: 0,
  running: 0,
  skipped: 0,
};

/** The list with its selection held here, as a host page would hold it. */
const Selectable = (args: ComponentProps<typeof AutomationRunHistory>) => {
  const [selected, setSelected] = useState(args.selectedId);
  return (
    <AutomationRunHistory
      {...args}
      summaries={args.summaries.map(withActivityEvidence)}
      selectedId={selected}
      onSelect={(id) => {
        setSelected(id);
        args.onSelect(id);
      }}
    />
  );
};

const meta = {
  title: "Components/Automations/Run history",
  component: AutomationRunHistory,
  tags: ["ai-generated"],
  decorators: [
    (Story) => (
      <div className="max-tablet:px-5 px-7 py-6">
        {/* The column the list is designed for beside the graph. */}
        <div className="max-tablet:max-w-none max-w-[340px]">
          <Story />
        </div>
      </div>
    ),
  ],
  args: {
    summaries: hallwayWeek,
    filter: "all",
    counts: { all: 8, problems: 1, completed: 5, skipped: 1, running: 1 },
    onFilterChange: fn(),
    selectedId: null,
    onSelect: fn(),
    status: "ready",
    onRetry: fn(),
    onLoadMore: fn(),
    entityLabels: historyEntityLabels,
    headingLevel: 2,
  },
  render: (args) => <Selectable {...args} />,
} satisfies Meta<typeof AutomationRunHistory>;
export default meta;
type Story = StoryObj<typeof meta>;

const rowOf = (canvasElement: HTMLElement, id: string) => {
  const found = canvasElement.querySelector<HTMLElement>(
    `[data-slot="timeline-item"][data-entry-id="${id}"] > button`
  );
  if (!found) {
    throw new Error(`No row ${id}`);
  }
  return found;
};
/** Waits until the household's zone has arrived and the rows replaced their placeholders. */
const rowsReady = (canvasElement: HTMLElement) =>
  waitFor(() =>
    expect(
      canvasElement.querySelector('[data-slot="history-placeholder"]')
    ).toBeNull()
  );
const dayHeadings = (canvasElement: HTMLElement) =>
  [...canvasElement.querySelectorAll('[data-slot="timeline-heading"]')].map(
    (heading) => heading.textContent
  );

/** A week of the dusk light: one Run a day, one failure, one Only if "no". */
export const Hallway: Story = {
  play: async ({ args, canvas, canvasElement }) => {
    await rowsReady(canvasElement);
    await expect(
      canvas.getByRole("heading", { level: 2, name: "History" })
    ).toBeVisible();
    await expect(dayHeadings(canvasElement)[0]).toBe("Today");
    await expect(
      canvasElement.querySelectorAll("[data-entry-id] > button")
    ).toHaveLength(hallwayWeek.length);
    await expect(canvas.getByText("The Only if check said no")).toBeVisible();
    // The day is in each row's name, even though its heading sits outside.
    await expect(rowOf(canvasElement, hallwayFailedId)).toHaveAccessibleName(
      /^\w{3}, \w{3} \d+, Failed Schedule \d+:\d{2}\s[AP]M/u
    );
    await userEvent.click(rowOf(canvasElement, hallwayFailedId));
    await expect(args.onSelect).toHaveBeenCalledWith(hallwayFailedId);
    await expect(rowOf(canvasElement, hallwayFailedId)).toHaveAttribute(
      "aria-pressed",
      "true"
    );
    await expect(rowOf(canvasElement, hallwayFailedId)).toHaveFocus();
  },
};

const porchSkips: AutomationHistorySummary[] = (
  [
    {
      reason: "conditions_false",
      condition_mode: "evaluated",
      condition_result: "false",
    },
    { reason: "automation_busy", condition_mode: "not_evaluated" },
    { reason: "stale_fact", condition_mode: "not_evaluated" },
    {
      reason: "conditions_unknown",
      condition_mode: "evaluated",
      condition_result: "unknown",
    },
  ] as const
).map((skip, index) => {
  const { id, automation_id, automation_name, revision, cause, recorded_at } =
    porchNights[index];
  return {
    id: id.replace("arn_", "ask_"),
    automation_id,
    automation_name,
    revision,
    cause,
    recorded_at,
    kind: "skip",
    bypass_requested: false,
    ...skip,
  };
});

/** Only a check that said no is an expected Skip. */
export const SkipReasons: Story = {
  args: {
    summaries: porchSkips,
    counts: { ...emptyCounts, all: 4, skipped: 4, problems: 3 },
  },
  play: async ({ canvas, canvasElement }) => {
    await rowsReady(canvasElement);
    const theme = getComputedStyle(canvasElement);
    const muted = theme.getPropertyValue("--muted-foreground").trim();
    const warning = theme.getPropertyValue("--warning").trim();
    const expectIcon = async (name: RegExp, color: string) => {
      const row = canvas.getByRole("button", { name });
      const icon = row.querySelector('[data-slot="activity-icon"]');
      await expect(icon).toBeVisible();
      await expect(icon).toHaveStyle({ color });
    };
    await expectIcon(/The Only if check said no/u, muted);
    await expectIcon(/Already running/u, warning);
    await expectIcon(/The matching report came too late/u, warning);
    await expectIcon(/The Only if check couldn't be answered/u, warning);
  },
};

/** Three busy nights of the motion light: each long run of successes folds. */
export const PorchBusyNights: Story = {
  args: {
    summaries: porchNights,
    counts: {
      ...emptyCounts,
      all: porchNights.length,
      completed: porchNights.length - 1,
      problems: 1,
    },
  },
  play: async ({ canvas, canvasElement }) => {
    await rowsReady(canvasElement);
    const more = canvasElement.querySelectorAll('[data-slot="history-more"]');
    await expect(more.length).toBeGreaterThanOrEqual(3);
    // The failure never hides inside a folded run.
    await expect(canvas.getByText("Failed")).toBeVisible();
    await expect(canvas.getAllByText("Porch sensor (Motion)")[0]).toBeVisible();
  },
};

/** A busy night expanded in place, then collapsed; focus stays on the control. */
export const PorchNightExpanded: Story = {
  args: PorchBusyNights.args,
  play: async ({ canvas, canvasElement }) => {
    await rowsReady(canvasElement);
    const before = canvasElement.querySelectorAll(
      "[data-entry-id] > button"
    ).length;
    const [expand] = canvas.getAllByRole("button", {
      name: /more successes/u,
    });
    expand.focus();
    await userEvent.keyboard("{Enter}");
    await expect(expand).toHaveFocus();
    await expect(expand).toHaveAttribute("aria-expanded", "true");
    await expect(
      canvasElement.querySelectorAll("[data-entry-id] > button").length
    ).toBeGreaterThan(before);
    const revealed = expand
      .closest("li")
      ?.nextElementSibling?.querySelector("button");
    if (!revealed) {
      throw new Error("Expected a revealed success");
    }
    await userEvent.click(revealed);
    await expect(expand).toBeDisabled();
    await expect(revealed).toHaveAttribute("aria-pressed", "true");
    await userEvent.click(revealed);
    await userEvent.click(expand);
    await expect(expand).toHaveFocus();
    await expect(
      canvasElement.querySelectorAll("[data-entry-id] > button")
    ).toHaveLength(before);
  },
};

const NeighborSelection = (
  args: ComponentProps<typeof AutomationRunHistory>
) => {
  const [selected, setSelected] = useState(args.selectedId);
  const index = args.summaries.findIndex((item) => item.id === selected);
  const older = index === -1 ? undefined : args.summaries[index + 1];
  return (
    <>
      <Button
        variant="outline"
        disabled={!older}
        onClick={() => older && setSelected(older.id)}
      >
        Older Run
      </Button>
      <AutomationRunHistory
        {...args}
        selectedId={selected}
        onSelect={setSelected}
      />
    </>
  );
};

/** A linked or neighboring Run reveals its group until the reader closes it. */
export const LinkedSuccess: Story = {
  args: {
    summaries: porchNights.slice(3, 7),
    counts: { ...emptyCounts, all: 4, completed: 4 },
    selectedId: porchNights[4].id,
  },
  render: (args) => <NeighborSelection {...args} />,
  play: async ({ args, canvas, canvasElement }) => {
    await rowsReady(canvasElement);
    const group = canvas.getByRole("button", { name: /3 more successes/u });
    const clearSelection = async () => {
      const row = rowOf(canvasElement, args.summaries[1].id);
      await expect(row).toHaveAttribute("aria-pressed", "true");
      await expect(group).toBeDisabled();
      row.focus();
      await userEvent.keyboard("{Enter}");
      await expect(row).toHaveFocus();
      await expect(row).toHaveAttribute("aria-pressed", "false");
      await expect(group).toHaveAttribute("aria-expanded", "true");
    };
    await clearSelection();
    await userEvent.click(group);
    await expect(group).toHaveAttribute("aria-expanded", "false");
    await userEvent.click(rowOf(canvasElement, args.summaries[0].id));
    await userEvent.click(canvas.getByRole("button", { name: "Older Run" }));
    await clearSelection();
  },
};

/** The bedtime routine's week, a Run still going at the top. */
export const Goodnight: Story = {
  args: { summaries: goodnightWeek, counts: goodnightCounts },
  play: async ({ canvas, canvasElement }) => {
    await rowsReady(canvasElement);
    await expect(canvas.getByText("Running")).toBeVisible();
    await expect(canvas.getByText("Waiting")).toBeVisible();
    await expect(canvas.getByText(/Bedside button \(Button\)/u)).toBeVisible();
    await expect(canvas.getByText(/Manual · Check bypassed/u)).toBeVisible();
  },
};

/** The host supplies the matches, even if none of them were on the first page. */
export const ProblemsFilter: Story = {
  args: {
    summaries: goodnightWeek.filter(
      (item) =>
        item.kind === "run" &&
        (item.status === "failed" || item.status === "interrupted")
    ),
    counts: goodnightCounts,
    filter: "problems",
  },
  play: async ({ args, canvas, canvasElement }) => {
    await rowsReady(canvasElement);
    await expect(
      canvas.getByRole("heading", { name: /History\s*· Problems/u })
    ).toBeVisible();
    await expect(canvas.getByText("Command failed")).toBeVisible();
    const trigger = canvas.getByRole("button", {
      name: "Filter history, 3 problems",
    });
    trigger.focus();
    await userEvent.keyboard("{Enter}");
    await expect(
      await canvas.findByRole("menuitem", { name: "Current: Problems 3" })
    ).toBeVisible();
    await userEvent.keyboard("{Home}{Enter}");
    await expect(args.onFilterChange).toHaveBeenCalledWith("all");
    await waitFor(() => expect(trigger).toHaveFocus());
  },
};

export const StableRows: Story = {
  args: {
    summaries: porchNights.slice(3, 5),
    counts: { ...emptyCounts, all: 2, completed: 2 },
  },
  play: async ({ args, canvasElement }) => {
    await rowsReady(canvasElement);
    const rows = args.summaries.map(({ id }) => rowOf(canvasElement, id));
    const [first] = rows;
    const bounds = () =>
      rows.map((row) => row.getBoundingClientRect().toJSON());
    const before = bounds();
    await expect(before.map((row) => row.height)).toEqual([53, 53]);
    await expect(before[1].y - before[0].y).toBe(53);
    await userEvent.click(first);
    await expect(first).toHaveAttribute("aria-pressed", "true");
    await expect(bounds()).toEqual(before);
    await userEvent.keyboard("{Enter}");
    await expect(first).toHaveAttribute("aria-pressed", "false");
    await expect(bounds()).toEqual(before);
  },
};

export const RefreshFailed: Story = {
  args: {
    refreshFailed: true,
    summaries: hallwayWeek.filter((entry) => entry.id !== hallwayRunningId),
    counts: { ...emptyCounts, all: 7, problems: 1, completed: 5, skipped: 1 },
  },
  play: async ({ args, canvas, canvasElement }) => {
    await rowsReady(canvasElement);
    await expect(canvas.getByRole("alert")).toHaveTextContent(
      "Couldn't refresh history."
    );
    await expect(rowOf(canvasElement, hallwayFailedId)).toBeVisible();
    await userEvent.click(canvas.getByRole("button", { name: "Try again" }));
    await expect(args.onRetry).toHaveBeenCalledTimes(1);
  },
};

/** Pressing the selected row again clears the selection. */
export const SelectedRow: Story = {
  args: {
    ...Goodnight.args,
    selectedId: lockFailedId,
  },
  play: async ({ args, canvasElement }) => {
    await rowsReady(canvasElement);
    await expect(rowOf(canvasElement, lockFailedId)).toHaveAttribute(
      "aria-pressed",
      "true"
    );
    await expect(
      canvasElement.querySelectorAll(
        '[data-entry-id] > button[aria-pressed="true"]'
      )
    ).toHaveLength(1);
    // Pressing the drawn entry again goes back to the plan.
    await userEvent.click(rowOf(canvasElement, lockFailedId));
    await expect(args.onSelect).toHaveBeenCalledWith(null);
  },
};

/** More pages exist: Show earlier asks for them, with global counts. */
export const PagingHasMore: Story = {
  args: {
    summaries: goodnightWeek.slice(0, 4),
    counts: goodnightCounts,
    hasMore: true,
  },
  play: async ({ args, canvas, canvasElement }) => {
    await rowsReady(canvasElement);
    await expect(
      canvas.getByRole("button", { name: "Filter history, 3 problems" })
    ).toBeVisible();
    await userEvent.click(
      canvas.getByRole("button", { name: "Show earlier runs" })
    );
    await expect(args.onLoadMore).toHaveBeenCalled();
  },
};

export const PagingLoadingMore: Story = {
  args: {
    ...PagingHasMore.args,
    loadingMore: true,
  },
  play: async ({ canvas, canvasElement }) => {
    await rowsReady(canvasElement);
    await expect(
      canvas.getByRole("button", { name: "Loading earlier runs…" })
    ).toBeDisabled();
  },
};

/** An earlier page failed: the loaded rows stay, and the notice retries in place. */
export const PagingLoadMoreFailed: Story = {
  args: {
    ...PagingHasMore.args,
    loadMoreFailed: true,
  },
  play: async ({ args, canvas, canvasElement }) => {
    await rowsReady(canvasElement);
    await expect(canvas.getByRole("alert")).toHaveTextContent(
      "Couldn't load earlier runs."
    );
    await expect(
      canvasElement.querySelectorAll("[data-entry-id] > button")
    ).toHaveLength(4);
    await userEvent.click(canvas.getByRole("button", { name: "Try again" }));
    await expect(args.onLoadMore).toHaveBeenCalled();
  },
};

export const NoProblems: Story = {
  args: {
    summaries: [],
    filter: "problems",
    counts: { ...emptyCounts, all: 7, completed: 7 },
  },
  globals: phone,
  play: async ({ args, canvas, canvasElement }) => {
    await rowsReady(canvasElement);
    await expect(canvas.getByText("No problems.")).toBeVisible();
    const trigger = canvas.getByRole("button", {
      name: "Filter history, 0 problems",
    });
    await expect(trigger.getBoundingClientRect().height).toBeGreaterThanOrEqual(
      44
    );
    await userEvent.click(trigger);
    const all = await canvas.findByRole("menuitem", { name: "All runs 7" });
    await expect(all.getBoundingClientRect().height).toBeGreaterThanOrEqual(44);
    await userEvent.click(all);
    await expect(args.onFilterChange).toHaveBeenCalledWith("all");
    await waitFor(() => expect(trigger).toHaveFocus());
  },
};

/** The first page is loading: placeholder rows at a ready row's height. */
export const FirstLoad: Story = {
  args: { summaries: [], counts: undefined, status: "loading" },
  play: async ({ canvas, canvasElement }) => {
    await expect(
      canvas.getByRole("list", { name: "Loading history" })
    ).toBeVisible();
    const placeholders = canvasElement.querySelectorAll(
      '[data-slot="history-placeholder"]'
    );
    await expect(placeholders).toHaveLength(6);
    await expect(placeholders[0].getBoundingClientRect().height).toBe(53);
  },
};

export const NeverRun: Story = {
  args: { summaries: [], counts: emptyCounts },
  play: async ({ canvas, canvasElement }) => {
    await rowsReady(canvasElement);
    await expect(canvas.getByText("Hasn't run yet")).toBeVisible();
    await expect(canvas.queryByText("No problems.")).toBeNull();
  },
};

/** The first page failed: an error with retry, never the empty state. */
export const LoadFailed: Story = {
  args: { summaries: [], counts: undefined, status: "failed" },
  play: async ({ args, canvas }) => {
    await expect(canvas.getByRole("alert")).toHaveTextContent(
      "Couldn't load this Automation's history."
    );
    await expect(canvas.queryByText("Hasn't run yet")).toBeNull();
    await userEvent.click(canvas.getByRole("button", { name: "Try again" }));
    await expect(args.onRetry).toHaveBeenCalled();
  },
};

export const GoodnightPhone: Story = {
  args: Goodnight.args,
  globals: phone,
  play: async ({ canvasElement }) => {
    await rowsReady(canvasElement);
    await expectNoHorizontalOverflow(canvasElement);
    const row = canvasElement.querySelector("[data-entry-id] > button");
    await expect(row?.getBoundingClientRect().height).toBeGreaterThanOrEqual(
      44
    );
  },
};
