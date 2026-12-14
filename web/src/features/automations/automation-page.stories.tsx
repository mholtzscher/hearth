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
} from "../../../.storybook/automation-history-fixtures";
import {
  goodnightAutomationId,
  hallwayAutomationId,
  householdAutomationHandlers,
  porchAutomationId,
} from "../../../.storybook/household-automation-fixtures";
import { expectNoHorizontalOverflow } from "../../../.storybook/play";
import { AutomationPage } from "./automation-page";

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

/** A failed Run selected: its row pressed and the Run drawn, in household time. */
export const FailedRunSelected: Story = {
  parameters: {
    route: {
      path: "/automations/:automationId",
      entry: `/automations/${goodnightAutomationId}?history_id=${goodnightLockFailedId}`,
    },
  },
  play: async ({ canvasElement }) => {
    await waitFor(() =>
      expect(summaryText(canvasElement)).toMatch(
        /^Nov 4, 10:30\sPM · Failed at “Lock Front door/u
      )
    );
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
    await expect(
      await canvas.findByRole("article", {
        name: /^Wait: 10 minutes, Waiting until 5:06\sAM$/u,
      })
    ).toBeVisible();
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

export const PhoneHistory: Story = {
  globals: { viewport: { value: "phone", isRotated: false } },
  play: async ({ canvas, canvasElement, userEvent }) => {
    await userEvent.click(
      await canvas.findByRole("button", { name: "History" })
    );
    const sheet = await canvas.findByRole("dialog", { name: "History" });
    await expect(sheet).toHaveAttribute("data-presentation", "sheet");
    await expect(
      within(sheet).getByRole("region", { name: "History" })
    ).toBeVisible();
    await expectNoHorizontalOverflow(canvasElement);
  },
};
