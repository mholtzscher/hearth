import type { Meta, StoryObj } from "@storybook/react-vite";
import { http, HttpResponse } from "msw";
import { expect } from "storybook/test";

import {
  automationGraphHandlers,
  graphHousehold,
} from "../../../.storybook/automation-graph-fixtures";
import {
  goodnightAutomationId,
  householdAutomationHandlers,
} from "../../../.storybook/household-automation-fixtures";
import { expectNoHorizontalOverflow } from "../../../.storybook/play";
import { AutomationLibrary } from "./automation-library";

const meta = {
  title: "Pages/Automations/Library",
  component: AutomationLibrary,
  tags: ["ai-generated"],
  parameters: {
    ...graphHousehold,
    route: { path: "/automations", entry: "/automations" },
    docs: {
      description: {
        component:
          "The household's Automations as cards. It takes no props; each card reads its own latest entry. Synthetic Core only.",
      },
    },
  },
  beforeEach({ msw, parameters }) {
    msw.use(
      ...householdAutomationHandlers(parameters.householdScenario),
      ...automationGraphHandlers()
    );
  },
} satisfies Meta<typeof AutomationLibrary>;
export default meta;
type Story = StoryObj<typeof meta>;

/** Three Automations by name, each with how it runs and how it last went. */
export const Loaded: Story = {
  play: async ({ canvas }) => {
    const names = await canvas.findAllByRole("heading", { level: 2 });
    await expect(names.map((name) => name.textContent)).toStrictEqual([
      "Goodnight routine",
      "Hallway light at dusk",
      "Porch light on motion",
    ]);
    await expect(
      canvas.getByRole("link", { name: "Goodnight routine" })
    ).toHaveAttribute("href", `/automations/${goodnightAutomationId}`);
    await expect(
      await canvas.findByText(/^Every day at 5:30\sPM$/u)
    ).toBeVisible();
    await expect(
      await canvas.findByText(/^Ran yesterday at 11:12\sPM$/u)
    ).toBeVisible();
  },
};

export const Loading: Story = {
  beforeEach({ msw }) {
    msw.use(
      http.get("/v1/automations", async ({ request }) => {
        const aborted = Promise.withResolvers<undefined>();
        request.signal.addEventListener(
          "abort",
          () => aborted.resolve(undefined),
          {
            once: true,
          }
        );
        await aborted.promise;
        return HttpResponse.error();
      })
    );
  },
  play: async ({ canvas, canvasElement }) => {
    await expect(
      await canvas.findByText("Loading Automations…")
    ).toBeInTheDocument();
    await expect(
      canvasElement.querySelectorAll(
        '[data-slot="automation-tile-placeholder"]'
      )
    ).toHaveLength(3);
  },
};

/** A failed list shows only its notice, never the empty state. */
export const LoadFailure: Story = {
  beforeEach({ msw }) {
    msw.use(
      http.get("/v1/automations", () =>
        HttpResponse.json({ detail: "Core is unavailable" }, { status: 503 })
      )
    );
  },
  play: async ({ canvas }) => {
    await expect(await canvas.findByRole("alert")).toHaveTextContent(
      "Couldn't load your Automations."
    );
    await expect(
      canvas.queryByText("Your first Automation starts with a question.")
    ).not.toBeInTheDocument();
  },
};

export const Empty: Story = {
  parameters: { householdScenario: { automations: [] } },
  play: async ({ canvas }) => {
    await expect(
      await canvas.findByText("Your first Automation starts with a question.")
    ).toBeVisible();
  },
};

export const Phone: Story = {
  globals: { viewport: { value: "phone", isRotated: false } },
  play: async ({ canvas, canvasElement }) => {
    await canvas.findByRole("link", { name: "Goodnight routine" });
    await expectNoHorizontalOverflow(canvasElement);
  },
};
