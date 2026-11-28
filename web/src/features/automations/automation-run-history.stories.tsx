import type { Meta, StoryObj } from "@storybook/react-vite";
import { useState } from "react";
import type { ComponentProps } from "react";
import { expect, fn, userEvent, waitFor, within } from "storybook/test";

import {
  automationGraphHandlers,
  goodnightDocument,
} from "../../../.storybook/automation-graph-fixtures";
import {
  goodnightLockFailedId as lockFailedId,
  goodnightWeek,
  hallwayFailedId,
  hallwayQuietWeek,
  hallwayWeek,
  historyEntityLabels,
  historyEntries,
  porchNights,
} from "../../../.storybook/automation-history-fixtures";
import { expectNoHorizontalOverflow } from "../../../.storybook/play";
import { usePhoneLayout } from "../../components/details-surface";
import { SegmentedControl } from "../../components/segmented-control";
import { cn } from "../../lib/utils";
import { AutomationRunHistory } from "./automation-run-history";
import { AutomationGraph } from "./graph/automation-graph";

const phone = { viewport: { value: "phone", isRotated: false } };

/** The list with its selection held here, as a host page would hold it. */
const Selectable = (args: ComponentProps<typeof AutomationRunHistory>) => {
  const [selected, setSelected] = useState(args.selectedId);
  return (
    <AutomationRunHistory
      {...args}
      selectedId={selected}
      onSelect={(id) => {
        setSelected(id);
        args.onSelect(id);
      }}
    />
  );
};

const meta = {
  title: "Components/AutomationRunHistory",
  component: AutomationRunHistory,
  tags: ["ai-generated"],
  decorators: [
    (Story, { parameters }) => (
      <div className="max-tablet:px-5 px-7 py-6">
        {/* The column the list is designed for beside the graph, unless a story lays out its own. */}
        <div
          className={cn(
            !parameters.ownLayout && "max-tablet:max-w-none max-w-[340px]"
          )}
        >
          <Story />
        </div>
      </div>
    ),
  ],
  args: {
    summaries: hallwayWeek,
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
    `[data-slot="timeline-entry"][data-entry-id="${id}"] > [data-slot="timeline-entry-press"]`
  );
  if (!found) {
    throw new Error(`No row ${id}`);
  }
  return found;
};
const dayHeadings = (canvasElement: HTMLElement) =>
  [...canvasElement.querySelectorAll('[data-slot="timeline-heading"]')].map(
    (heading) => heading.textContent
  );

/** A week of the dusk light: one Run a day, one failure, one Only if "no". */
export const Hallway: Story = {
  play: async ({ args, canvas, canvasElement }) => {
    await expect(
      canvas.getByRole("heading", { level: 2, name: "History" })
    ).toBeVisible();
    await expect(dayHeadings(canvasElement)[0]).toBe("Today");
    await expect(
      canvasElement.querySelectorAll('[data-slot="timeline-entry-press"]')
    ).toHaveLength(hallwayWeek.length);
    await expect(
      canvas.getByText("Didn't run: the Only if check said no")
    ).toBeVisible();
    // The day is in each row's name, even though its heading sits outside.
    await expect(rowOf(canvasElement, hallwayFailedId)).toHaveAccessibleName(
      /^\w{3}, \w{3} \d+, \d+:\d{2}\s[AP]M Failed$/u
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

/** Three busy nights of the motion light: each long run of successes folds. */
export const PorchBusyNights: Story = {
  args: { summaries: porchNights },
  play: async ({ canvas, canvasElement }) => {
    const more = canvasElement.querySelectorAll('[data-slot="history-more"]');
    await expect(more.length).toBeGreaterThanOrEqual(3);
    // The failure never hides inside a folded run.
    await expect(canvas.getByText("Failed")).toBeVisible();
    // A motion light's ordinary start goes unsaid.
    await expect(canvas.queryByText(/started by/u)).not.toBeInTheDocument();
  },
};

/** A busy night expanded in place, then collapsed; focus stays on the control. */
export const PorchNightExpanded: Story = {
  args: { summaries: porchNights },
  play: async ({ canvas, canvasElement }) => {
    const before = canvasElement.querySelectorAll(
      '[data-slot="timeline-entry-press"]'
    ).length;
    const [expand] = canvas.getAllByRole("button", {
      name: /^Expand: \d+ more worked$/u,
    });
    await userEvent.click(expand);
    await expect(expand).toHaveFocus();
    await expect(expand).toHaveAttribute("aria-expanded", "true");
    await expect(
      canvasElement.querySelectorAll('[data-slot="timeline-entry-press"]')
        .length
    ).toBeGreaterThan(before);
    await userEvent.click(expand);
    await expect(expand).toHaveFocus();
    await expect(
      canvasElement.querySelectorAll('[data-slot="timeline-entry-press"]')
    ).toHaveLength(before);
  },
};

/** The bedtime routine's week, a Run still going at the top. */
export const Goodnight: Story = {
  args: { summaries: goodnightWeek },
  play: async ({ canvas }) => {
    await expect(canvas.getByText("Running")).toBeVisible();
    await expect(
      canvas.getByText(/started by Button \(Bedside button\)/u)
    ).toBeVisible();
    await expect(
      canvas.getByText(/started by hand, check bypassed/u)
    ).toBeVisible();
  },
};

/** Problems keeps failures and stops; an Only if "no" is the Automation working. */
export const ProblemsFilter: Story = {
  args: { summaries: goodnightWeek },
  play: async ({ canvas, canvasElement }) => {
    const problems = canvas.getByRole("button", { name: "Problems 3" });
    await userEvent.click(problems);
    await expect(problems).toHaveFocus();
    const rows = [
      ...canvasElement.querySelectorAll<HTMLElement>(
        '[data-slot="timeline-entry"]'
      ),
    ];
    await expect(rows.map((row) => row.dataset.tone)).toStrictEqual([
      "error",
      "warn",
      "warn",
    ]);
  },
};

/** A selected row is drawn on the graph; Show the plan clears it. */
export const SelectedRow: Story = {
  args: { summaries: goodnightWeek, selectedId: lockFailedId },
  play: async ({ args, canvas, canvasElement }) => {
    await expect(rowOf(canvasElement, lockFailedId)).toHaveAttribute(
      "aria-pressed",
      "true"
    );
    await expect(
      canvasElement.querySelectorAll(
        '[data-slot="timeline-entry-press"][aria-pressed="true"]'
      )
    ).toHaveLength(1);
    await userEvent.click(
      canvas.getByRole("button", { name: "Show the plan" })
    );
    await expect(args.onSelect).toHaveBeenCalledWith(null);
    await expect(
      canvas.queryByRole("button", { name: "Show the plan" })
    ).not.toBeInTheDocument();
  },
};

/** More pages exist: Show earlier asks for them, and Problems shows no count. */
export const PagingHasMore: Story = {
  args: { summaries: goodnightWeek, hasMore: true },
  play: async ({ args, canvas }) => {
    await expect(
      canvas.getByRole("button", { name: "Problems" })
    ).toBeVisible();
    await userEvent.click(
      canvas.getByRole("button", { name: "Show earlier runs" })
    );
    await expect(args.onLoadMore).toHaveBeenCalled();
  },
};

export const PagingLoadingMore: Story = {
  args: { summaries: goodnightWeek, hasMore: true, loadingMore: true },
  play: async ({ canvas }) => {
    await expect(
      canvas.getByRole("button", { name: "Loading earlier runs…" })
    ).toBeDisabled();
  },
};

/** An earlier page failed: the loaded rows stay, and the notice retries in place. */
export const PagingLoadMoreFailed: Story = {
  args: { summaries: goodnightWeek, hasMore: true, loadMoreFailed: true },
  play: async ({ args, canvas, canvasElement }) => {
    await expect(canvas.getByRole("alert")).toHaveTextContent(
      "Couldn't load earlier runs."
    );
    await expect(
      canvasElement.querySelectorAll('[data-slot="timeline-entry-press"]')
    ).toHaveLength(goodnightWeek.length);
    await userEvent.click(canvas.getByRole("button", { name: "Try again" }));
    await expect(args.onLoadMore).toHaveBeenCalled();
  },
};

/** Problems with none loaded, while more pages exist. */
export const NoProblemsLoaded: Story = {
  args: {
    summaries: hallwayQuietWeek,
    hasMore: true,
  },
  play: async ({ canvas }) => {
    await userEvent.click(canvas.getByRole("button", { name: "Problems" }));
    await expect(
      canvas.getByText("No problems in what's loaded.")
    ).toBeVisible();
    await expect(
      canvas.getByRole("button", { name: "Show earlier runs" })
    ).toBeVisible();
  },
};

/** The first page is loading: placeholder rows at a ready row's height. */
export const FirstLoad: Story = {
  args: { summaries: [], status: "loading" },
  play: async ({ canvas, canvasElement }) => {
    await expect(
      canvas.getByRole("list", { name: "Loading history" })
    ).toBeVisible();
    const placeholder = canvasElement.querySelector(
      '[data-slot="history-placeholder"]'
    );
    // A row at a desk is 36px, and 44px for touch or on a phone; the placeholder matches.
    await expect(
      placeholder?.getBoundingClientRect().height
    ).toBeGreaterThanOrEqual(36);
  },
};

export const NeverRun: Story = {
  args: { summaries: [] },
  play: async ({ canvas }) => {
    await expect(canvas.getByText("Hasn't run yet")).toBeVisible();
    await expect(canvas.queryByRole("group", { name: "Show" })).toBeNull();
  },
};

/** The first page failed: an error with retry, never the empty state. */
export const LoadFailed: Story = {
  args: { summaries: [], status: "failed" },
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
  args: { summaries: goodnightWeek },
  globals: phone,
  play: async ({ canvasElement }) => {
    await expectNoHorizontalOverflow(canvasElement);
    const row = canvasElement.querySelector(
      '[data-slot="timeline-entry-press"]'
    );
    await expect(row?.getBoundingClientRect().height).toBeGreaterThanOrEqual(
      44
    );
  },
};

// History with graph: a story-only harness to feel the interaction.

const HistoryWithGraphHarness = () => {
  const [selected, setSelected] = useState<string | null>(null);
  const [view, setView] = useState<"graph" | "history">("history");
  const phoneLayout = usePhoneLayout();
  const entry = selected ? historyEntries.get(selected) : undefined;
  const list = (
    <AutomationRunHistory
      summaries={goodnightWeek}
      selectedId={selected}
      onSelect={(id) => {
        setSelected(id);
        if (id && phoneLayout) {
          setView("graph");
        }
      }}
      status="ready"
      entityLabels={historyEntityLabels}
      headingLevel={2}
    />
  );
  const graph = (
    <AutomationGraph
      document={goodnightDocument}
      headingLevel={2}
      {...(entry ? { historyEntry: entry } : {})}
    />
  );
  if (phoneLayout) {
    return (
      <div className="grid gap-4">
        <SegmentedControl
          label="View"
          value={view}
          onValueChange={setView}
          size="touch"
          options={[
            { value: "graph", label: "Graph" },
            { value: "history", label: "History" },
          ]}
        />
        {/* Both stay mounted, so the graph keeps its detail level. */}
        <div hidden={view !== "history"}>{list}</div>
        <div hidden={view !== "graph"}>{graph}</div>
      </div>
    );
  }
  return (
    <div className="grid grid-cols-[340px_minmax(0,1fr)] items-start gap-8">
      {list}
      {graph}
    </div>
  );
};

/**
 * The list beside the Goodnight graph: selecting a row draws that Run, Show the
 * plan returns to the plan, and the graph keeps its detail level throughout.
 */
export const HistoryWithGraph: Story = {
  parameters: { ownLayout: true },
  beforeEach: ({ msw }) => {
    msw.use(...automationGraphHandlers());
  },
  render: () => <HistoryWithGraphHarness />,
  play: async ({ canvas, canvasElement }) => {
    const row = rowOf(canvasElement, lockFailedId);
    await userEvent.click(row);
    await expect(row).toHaveFocus();
    await waitFor(() =>
      expect(
        canvasElement.querySelector('[data-slot="automation-graph-summary"]')
          ?.textContent
      ).toMatch(/Failed at “Lock Front door \(Front door lock\)”/u)
    );
    await userEvent.click(canvas.getByRole("button", { name: "Every step" }));
    await userEvent.click(
      canvas.getByRole("button", { name: "Show the plan" })
    );
    await waitFor(() =>
      expect(
        canvasElement.querySelector('[data-slot="automation-graph-summary"]')
      ).toBeNull()
    );
    // The graph kept the detail level chosen while a Run was drawn.
    await expect(
      within(canvasElement).getByRole("button", {
        name: "Every step",
        pressed: true,
      })
    ).toBeVisible();
  },
};

export const HistoryWithGraphPhone: Story = {
  ...HistoryWithGraph,
  globals: phone,
  play: async ({ canvas, canvasElement }) => {
    await userEvent.click(rowOf(canvasElement, lockFailedId));
    // Choosing a Run on a phone shows it on the graph.
    await expect(
      canvas.getByRole("button", { name: "Graph", pressed: true })
    ).toBeVisible();
    await waitFor(() =>
      expect(
        canvasElement.querySelector('[data-slot="automation-graph-summary"]')
          ?.textContent
      ).toMatch(/Failed at/u)
    );
    await expectNoHorizontalOverflow(canvasElement);
  },
};
