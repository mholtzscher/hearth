import type { Meta, StoryObj } from "@storybook/react-vite";
import { http, HttpResponse } from "msw";
import { expect, waitFor, within } from "storybook/test";

import {
  automationGraphHandlers,
  graphHousehold,
} from "../../../.storybook/automation-graph-fixtures";
import {
  goodnightLockFailedId,
  hallwayRunningId,
  summaryOf,
} from "../../../.storybook/automation-history-fixtures";
import {
  hallwayManual,
  hallwaySucceeded,
} from "../../../.storybook/automation-run-fixtures";
import {
  goodnightAutomationId,
  hallwayAutomationId,
  householdAutomationHandlers,
  porchAutomationId,
} from "../../../.storybook/household-automation-fixtures";
import { expectNoHorizontalOverflow } from "../../../.storybook/play";
import { AutomationPage } from "./automation-page";
import { node, placed } from "./flow/flow-story-helpers";

const meta = {
  title: "Pages/Automations/Page",
  component: AutomationPage,
  tags: ["ai-generated"],
  parameters: {
    ...graphHousehold,
    route: {
      path: "/automations/:automationId",
      entry: `/automations/${goodnightAutomationId}`,
    },
    docs: {
      description: {
        component:
          "An Automation's household page: Run history beside the Automation flow, with Run now, On and Off, Edit, Ask Hearth to change and Remove. It takes no props. Synthetic Core only.",
      },
    },
  },
  beforeEach({ msw, parameters }) {
    msw.use(
      ...householdAutomationHandlers(parameters.householdScenario),
      ...automationGraphHandlers()
    );
  },
} satisfies Meta<typeof AutomationPage>;
export default meta;
type Story = StoryObj<typeof meta>;

const summaryText = (canvasElement: HTMLElement) =>
  canvasElement.querySelector('[data-slot="flow-run-summary"]')?.textContent;

const readViewport = (canvasElement: HTMLElement) => {
  const start = node(canvasElement, "#start/trigger/nightly");
  const frame = start.closest(".react-flow");
  const viewport = start.closest(".react-flow__viewport");
  if (!(frame && viewport)) {
    throw new Error("Missing flow viewport");
  }
  const {
    a: zoom,
    e: x,
    f: y,
  } = new DOMMatrix(getComputedStyle(viewport).transform);
  const bounds = frame.getBoundingClientRect();
  const card = start.getBoundingClientRect();
  return {
    width: bounds.width,
    x,
    y,
    zoom,
    cardX: card.x - bounds.x - x,
    cardY: card.y - bounds.y - y,
    cardWidth: card.width,
    cardHeight: card.height,
  };
};

const readyViewport = async (canvasElement: HTMLElement) => {
  await placed(canvasElement);
  return waitFor(() => {
    const view = readViewport(canvasElement);
    expect(view.y).toBeGreaterThan(0);
    return view;
  });
};

/** Opening and closing History twice keeps the user's zoom and world center. */
export const HistoryViewport: Story = {
  play: async ({ canvas, canvasElement, userEvent }) => {
    const initial = await readyViewport(canvasElement);
    await userEvent.click(canvas.getByRole("button", { name: "Zoom In" }));
    const before = await waitFor(() => {
      const view = readViewport(canvasElement);
      expect(view.zoom).toBeGreaterThan(initial.zoom);
      return view;
    });
    const toggle = canvas.getByRole("button", { name: "History" });
    const openAndClose = async () => {
      await userEvent.click(toggle);
      await waitFor(() => {
        const view = readViewport(canvasElement);
        const delta = view.width - before.width;
        expect(delta).toBeLessThan(0);
        expect(view.x).toBeCloseTo(before.x + delta / 2, 1);
        expect(view.y).toBe(before.y);
        expect(view.zoom).toBe(before.zoom);
        expect(view.cardX).toBeCloseTo(before.cardX, 1);
        expect(view.cardY).toBeCloseTo(before.cardY, 1);
        expect(view.cardWidth).toBeCloseTo(before.cardWidth, 1);
        expect(view.cardHeight).toBeCloseTo(before.cardHeight, 1);
      });
      await userEvent.click(toggle);
      await waitFor(() =>
        expect(readViewport(canvasElement)).toStrictEqual(before)
      );
    };
    await openAndClose();
    await openAndClose();
  },
};

/** The plan, with the week's history beside it. */
export const Plan: Story = {
  play: async ({ canvas, canvasElement, userEvent }) => {
    await expect(
      await canvas.findByRole("heading", {
        level: 1,
        name: "Goodnight routine",
      })
    ).toBeVisible();
    await expect(await canvas.findByText("On · runs by itself")).toBeVisible();
    await expect(
      await canvas.findByRole("region", { name: "Goodnight routine" })
    ).toBeVisible();
    await expect(summaryText(canvasElement)).toBeUndefined();
    // History waits to be asked for, and the switch sits behind ⋯.
    await expect(canvas.queryByRole("region", { name: "History" })).toBeNull();
    await userEvent.click(canvas.getByRole("button", { name: "More actions" }));
    await expect(
      await within(canvasElement.ownerDocument.body).findByRole("switch", {
        name: "Automatic Runs",
      })
    ).toBeChecked();
  },
};

const rowGeometry = (row: HTMLElement) => {
  const { x, y, width, height } = row.getBoundingClientRect();
  return {
    x,
    y,
    width,
    height,
    text: row.textContent,
    icon: row.querySelector("svg")?.innerHTML,
  };
};

/** Selecting a Run only repaints its row, even while the graph waits for Core. */
export const DeferredRunDetail: Story = {
  parameters: {
    route: {
      path: "/automations/:automationId",
      entry: `/automations/${hallwayAutomationId}`,
    },
    householdScenario: {
      history: {
        [hallwayAutomationId]: [
          summaryOf(hallwaySucceeded),
          summaryOf(hallwayManual),
        ],
      },
    },
  },
  play: async ({ canvas, canvasElement, msw, userEvent }) => {
    const requested = Promise.withResolvers<undefined>();
    const release = Promise.withResolvers<undefined>();
    msw.use(
      http.get(
        `/v1/automations/${hallwayAutomationId}/history/${summaryOf(hallwaySucceeded).id}`,
        async () => {
          requested.resolve(undefined);
          await release.promise;
          return HttpResponse.json(hallwaySucceeded);
        }
      )
    );
    await userEvent.click(
      await canvas.findByRole("button", { name: "History" })
    );
    const history = within(
      await canvas.findByRole("region", { name: "History" })
    );
    const scheduled = await history.findByRole("button", {
      name: /Ran Schedule/u,
    });
    const manual = await history.findByRole("button", { name: /Ran Manual/u });
    const measure = () => [rowGeometry(scheduled), rowGeometry(manual)];
    const before = measure();
    await expect(before.map((row) => row.height)).toEqual([53, 53]);
    await expect(before[1].y - before[0].y).toBe(53);
    try {
      await userEvent.click(scheduled);
      await requested.promise;
      await expect(scheduled).toHaveAttribute("aria-pressed", "true");
      await expect(summaryText(canvasElement)).toBeUndefined();
      await expect(measure()).toEqual(before);
    } finally {
      release.resolve(undefined);
    }
    await waitFor(() => expect(summaryText(canvasElement)).toBeTruthy());
    await expect(measure()).toEqual(before);
    await userEvent.click(scheduled);
    await waitFor(() => expect(summaryText(canvasElement)).toBeUndefined());
    await expect(scheduled).toHaveAttribute("aria-pressed", "false");
    await expect(measure()).toEqual(before);
  },
};

/** A failed Run selected: its row pressed and the Run drawn, in household time. */
export const FailedRunSelected: Story = {
  parameters: {
    route: {
      path: "/automations/:automationId",
      entry: `/automations/${goodnightAutomationId}?history_id=${goodnightLockFailedId}`,
    },
  },
  play: async ({ canvas, canvasElement, userEvent }) => {
    await waitFor(() =>
      expect(summaryText(canvasElement)).toMatch(
        /^Nov 4, 10:30\sPM · Failed at “Lock Front door/u
      )
    );
    const history = within(
      await canvas.findByRole("region", { name: "History" })
    );
    const selected = await history.findByRole("button", { pressed: true });
    await expect(selected).toHaveTextContent("Command failed");
    const drawn = summaryText(canvasElement);
    const trigger = history.getByRole("button", {
      name: "Filter history, 3 problems",
    });
    trigger.focus();
    await userEvent.keyboard("{Enter}");
    await history.findByRole("menuitem", { name: "Completed 5" });
    await userEvent.keyboard("{Home}{ArrowDown}{ArrowDown}{Enter}");
    await history.findAllByRole("button", { name: /Ran /u });
    await expect(history.queryByRole("button", { pressed: true })).toBeNull();
    await expect(summaryText(canvasElement)).toBe(drawn);
    await expect(
      canvas.queryByRole("button", { name: "Show the plan" })
    ).toBeNull();
    await expect(
      canvas.getByRole("button", { name: "Older Run" })
    ).toBeDisabled();
    await expect(
      canvas.getByRole("button", { name: "Newer Run" })
    ).toBeDisabled();
    await waitFor(() => expect(trigger).toHaveFocus());
    await userEvent.click(trigger);
    await userEvent.click(
      await history.findByRole("menuitem", { name: "Problems 3" })
    );
    await expect(
      await history.findByRole("button", { pressed: true })
    ).toHaveTextContent("Command failed");
    await expect(summaryText(canvasElement)).toBe(drawn);
    await userEvent.click(
      history.getByRole("button", { name: "Close History" })
    );
    await waitFor(() => expect(summaryText(canvasElement)).toBeUndefined());
    await userEvent.click(canvas.getByRole("button", { name: "History" }));
    const reopened = within(
      await canvas.findByRole("region", { name: /History\s*· Problems/u })
    );
    await reopened.findByRole("heading", { name: /History\s*· Problems/u });
    await expect(reopened.queryByRole("button", { pressed: true })).toBeNull();
    await userEvent.click(
      await reopened.findByRole("button", { name: /Command failed/u })
    );
    await waitFor(() => expect(summaryText(canvasElement)).toBe(drawn));
  },
};

/** A Run still going: it draws as it runs, and the page rereads it while it does. */
export const RunningRunSelected: Story = {
  parameters: {
    route: {
      path: "/automations/:automationId",
      entry: `/automations/${hallwayAutomationId}?history_id=${hallwayRunningId}`,
    },
  },
  play: async ({ canvas, canvasElement }) => {
    await waitFor(() =>
      expect(summaryText(canvasElement)).toMatch(
        /^Started by hand · 4:56\sAM · Running/u
      )
    );
    await expect(canvas.getByText(/^Waiting until 5:06\sAM$/u)).toBeVisible();
  },
};

export const NeverRun: Story = {
  parameters: {
    route: {
      path: "/automations/:automationId",
      entry: `/automations/${porchAutomationId}`,
    },
    householdScenario: { history: { [porchAutomationId]: [] } },
  },
  play: async ({ canvas, userEvent }) => {
    await userEvent.click(
      await canvas.findByRole("button", { name: "History" })
    );
    await expect(await canvas.findByText("Hasn't run yet")).toBeVisible();
    await expect(
      await canvas.findByRole("region", { name: "Porch light on motion" })
    ).toBeVisible();
  },
};

/** A Run link whose Run has aged out shows the plan and says so. */
export const RunNoLongerKept: Story = {
  parameters: {
    route: {
      path: "/automations/:automationId",
      entry: `/automations/${goodnightAutomationId}?history_id=arn_01990000-0000-7000-8000-000000000001`,
    },
  },
  play: async ({ canvas }) => {
    await expect(
      await canvas.findByText("That Run is no longer kept. Showing the plan.")
    ).toBeVisible();
  },
};

export const NotFound: Story = {
  parameters: {
    route: {
      path: "/automations/:automationId",
      entry: "/automations/aut_01990000-0000-7000-8000-000000000009",
    },
  },
  play: async ({ canvas }) => {
    await expect(
      await canvas.findByRole("heading", {
        name: "This Automation no longer exists",
      })
    ).toBeVisible();
    await expect(
      canvas.getByRole("link", { name: "See your Automations" })
    ).toHaveAttribute("href", "/automations");
  },
};

export const LoadFailed: Story = {
  beforeEach({ msw }) {
    msw.use(
      http.get(`/v1/automations/${goodnightAutomationId}`, () =>
        HttpResponse.json({ detail: "Core is unavailable" }, { status: 503 })
      )
    );
  },
  play: async ({ canvas }) => {
    await expect(await canvas.findByRole("alert")).toHaveTextContent(
      "Couldn't load this Automation."
    );
    await expect(
      canvas.getByRole("button", { name: "Try again" })
    ).toBeVisible();
  },
};

/** A definition this version cannot draw: the page says so. */
export const CannotDraw: Story = {
  beforeEach({ msw }) {
    msw.use(
      http.get(`/v1/automations/${goodnightAutomationId}`, () =>
        HttpResponse.json({
          id: goodnightAutomationId,
          revision: 2,
          created_at: "2026-10-01T12:00:00Z",
          updated_at: "2026-11-01T12:00:00Z",
          definition: {
            name: "Goodnight routine",
            enabled: true,
            triggers: [],
            steps: [{ id: "beam", kind: "teleport" }],
          },
        })
      )
    );
  },
  play: async ({ canvas }) => {
    await expect(
      await canvas.findByText(/This Automation cannot be shown/u)
    ).toBeVisible();
  },
};

export const PhoneGraph: Story = {
  globals: { viewport: { value: "phone", isRotated: false } },
  play: async ({ canvas, canvasElement }) => {
    await canvas.findByRole("region", { name: "Goodnight routine" });
    await expect(
      canvas.getByRole("button", { name: "History", expanded: false })
    ).toBeVisible();
    await expectNoHorizontalOverflow(canvasElement);
  },
};

export const PhoneRunLink: Story = {
  globals: { viewport: { value: "phone", isRotated: false } },
  parameters: FailedRunSelected.parameters,
  play: async ({ canvas, canvasElement, userEvent }) => {
    await waitFor(() =>
      expect(summaryText(canvasElement)).toMatch(/Failed at/u)
    );
    await expect(
      canvas.getByRole("button", { name: "History", expanded: false })
    ).toBeVisible();
    await expectNoHorizontalOverflow(canvasElement);
    await userEvent.click(
      canvas.getByRole("button", { name: "Show the plan" })
    );
    await waitFor(() => expect(summaryText(canvasElement)).toBeUndefined());
  },
};

export const PhoneHistory: Story = {
  globals: { viewport: { value: "phone", isRotated: false } },
  play: async ({ canvas, canvasElement, userEvent }) => {
    const open = await canvas.findByRole("button", { name: "History" });
    const before = await readyViewport(canvasElement);
    await userEvent.click(open);
    const sheet = await canvas.findByRole("dialog", { name: "History" });
    await expect(sheet).toHaveAttribute("data-presentation", "sheet");
    await expect(readViewport(canvasElement)).toStrictEqual(before);
    await expect(
      within(sheet).getByRole("region", { name: "History" })
    ).toBeVisible();
    await expectNoHorizontalOverflow(canvasElement);
    await userEvent.click(
      await within(sheet).findByRole("button", {
        name: "Filter history, 3 problems",
      })
    );
    await userEvent.click(
      await within(sheet).findByRole("menuitem", { name: "Problems 3" })
    );
    await within(sheet).findByRole("heading", {
      name: /History\s*· Problems/u,
    });
    await userEvent.click(
      await within(sheet).findByRole("button", { name: /Command failed/u })
    );
    await waitFor(() => expect(open).toHaveFocus());
    await expect(canvas.queryByRole("dialog", { name: "History" })).toBeNull();
    await waitFor(() =>
      expect(summaryText(canvasElement)).toMatch(/Failed at/u)
    );
    const drawn = await readyViewport(canvasElement);
    await expect(
      canvas.getByRole("button", { name: "Show the plan" })
    ).toBeVisible();
    await userEvent.click(open);
    const reopened = await canvas.findByRole("dialog", { name: "History" });
    await within(reopened).findByRole("heading", {
      name: /History\s*· Problems/u,
    });
    await expect(
      await within(reopened).findByRole("button", { pressed: true })
    ).toHaveTextContent("Command failed");
    await expect(readViewport(canvasElement)).toStrictEqual(drawn);
    await userEvent.keyboard("{Escape}");
    await waitFor(() => expect(open).toHaveFocus());
    await expect(canvas.queryByRole("dialog", { name: "History" })).toBeNull();
    await waitFor(() => expect(summaryText(canvasElement)).toBeUndefined());
    await userEvent.click(open);
    const cleared = await canvas.findByRole("dialog", { name: "History" });
    await within(cleared).findByRole("heading", {
      name: /History\s*· Problems/u,
    });
    await expect(
      within(cleared).queryByRole("button", { pressed: true })
    ).toBeNull();
    await userEvent.click(
      await within(cleared).findByRole("button", { name: /Command failed/u })
    );
    await userEvent.click(
      await canvas.findByRole("button", { name: "Show the plan" })
    );
    await waitFor(() => expect(summaryText(canvasElement)).toBeUndefined());
    await userEvent.click(open);
    await canvas.findByRole("dialog", { name: "History" });
    await expectNoHorizontalOverflow(canvasElement);
  },
};
