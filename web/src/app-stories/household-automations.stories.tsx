import type { Meta } from "@storybook/react-vite";
import { expect, waitFor, within } from "storybook/test";

import { applicationMeta } from "../../.storybook/application";
import type {
  ApplicationContext,
  ApplicationStory,
} from "../../.storybook/application";
import { createApplicationHandlers } from "../../.storybook/application-fixtures";
import {
  automationGraphHandlers,
  graphHousehold,
  graphWithHallwayLamp,
} from "../../.storybook/automation-graph-fixtures";
import {
  goodnightLockFailedId,
  hallwayFailedId,
  hallwayRunningId,
  hallwayWeek,
} from "../../.storybook/automation-history-fixtures";
import { idleHallwayLamp } from "../../.storybook/automation-run-fixtures";
import {
  goodnightAutomationId,
  hallwayAutomationId,
  householdAutomationHandlers,
} from "../../.storybook/household-automation-fixtures";
import { expectNoHorizontalOverflow } from "../../.storybook/play";
import App from "../app";

const meta = {
  title: "Application/Automations/Household",
  component: App,
  tags: ["ai-generated", "!autodocs"],
  decorators: applicationMeta.decorators,
  parameters: {
    ...applicationMeta.parameters,
    ...graphHousehold,
    appPath: "/automations",
  },
  argTypes: applicationMeta.argTypes,
  loaders: applicationMeta.loaders,
  beforeEach: ({ msw, loaded, parameters }) => {
    // The household handlers come first, so they answer before the generic ones.
    msw.use(
      ...householdAutomationHandlers(parameters.householdScenario),
      ...automationGraphHandlers(),
      ...createApplicationHandlers()
    );
    return () => loaded.router.dispose();
  },
  render: (_args, { loaded }) => <App router={loaded.router} />,
} satisfies Meta<typeof App>;
export default meta;

const summaryText = (canvasElement: HTMLElement) =>
  canvasElement.querySelector('[data-slot="flow-run-summary"]')?.textContent;
const pathOf = ({ loaded }: Pick<ApplicationContext, "loaded">) =>
  `${loaded.router.state.location.pathname}${loaded.router.state.location.search}`;

/** From the list to an Automation's page: its graph beside its history. */
export const ListToPage: ApplicationStory = {
  play: async ({ canvas, userEvent }) => {
    const link = await canvas.findByRole("link", { name: "Goodnight routine" });
    // Each card loads its own latest outcome, in household time.
    const latest = [
      ["Goodnight routine", /^Running, started today at 4:58\sAM$/u],
      ["Hallway light at dusk", /^Running, started today at 4:56\sAM$/u],
      ["Porch light on motion", /^Ran yesterday at 11:12\sPM$/u],
    ] as const;
    await Promise.all(
      latest.map(async ([name, outcome]) => {
        const card = await canvas.findByRole("article", { name });
        await expect(await within(card).findByText(outcome)).toBeVisible();
      })
    );
    await userEvent.click(link);
    await expect(
      await canvas.findByRole("heading", {
        level: 1,
        name: "Goodnight routine",
      })
    ).toBeVisible();
    await expect(
      canvas.queryByRole("link", { name: "Open in Development" })
    ).toBeNull();
    // History waits to be asked for, then sits beside the flow.
    await userEvent.click(
      canvas.getByRole("button", { name: "History", expanded: false })
    );
    await expect(
      await canvas.findByRole("region", { name: "History" })
    ).toBeVisible();
  },
};

/** Edit turns the page's bar to editing and the flow editable, in place. */
export const EditOnThePage: ApplicationStory = {
  parameters: { appPath: `/automations/${goodnightAutomationId}` },
  play: async ({ canvas, userEvent }) => {
    await userEvent.click(await canvas.findByRole("button", { name: "Edit" }));
    await expect(
      await canvas.findByText("Editing · no changes yet")
    ).toBeVisible();
    const pluses = await canvas.findAllByRole("button", {
      name: "Add a Step here",
    });
    await expect(pluses.length).toBeGreaterThan(0);
    await expect(canvas.getByRole("button", { name: "Save" })).toBeDisabled();
    await expect(canvas.queryByRole("button", { name: "Edit" })).toBeNull();
    await expect(canvas.queryByRole("button", { name: "History" })).toBeNull();
    await userEvent.click(canvas.getByRole("button", { name: "Cancel" }));
    await expect(
      await canvas.findByRole("button", { name: "Edit" })
    ).toBeVisible();
  },
};

/** Save lands the change, leaves editing, and the page shows the new revision. */
export const EditAndSave: ApplicationStory = {
  parameters: { appPath: `/automations/${hallwayAutomationId}` },
  play: async ({ canvas, canvasElement, userEvent }) => {
    await userEvent.click(await canvas.findByRole("button", { name: "Edit" }));
    await canvas.findByText("Editing · no changes yet");
    const toggle = canvas.getByRole("switch", { name: "Automatic Runs" });
    await userEvent.click(toggle);
    await waitFor(() => expect(toggle).toBeEnabled());
    await expect(toggle).not.toBeChecked();
    await expect(canvas.getByRole("button", { name: "Save" })).toBeDisabled();
    const card = await waitFor(() => {
      const found = canvasElement.querySelector<HTMLElement>(
        '[data-node-id="settle"]'
      );
      if (!found) {
        throw new Error("No Wait card yet");
      }
      return found;
    });
    await userEvent.click(card);
    const duration = await within(card).findByLabelText("Duration");
    await userEvent.clear(duration);
    await userEvent.type(duration, "5{Enter}");
    await expect(
      await canvas.findByText("Editing · unsaved changes")
    ).toBeVisible();
    await expect(toggle).toBeDisabled();
    await userEvent.click(canvas.getByRole("button", { name: "Save" }));
    const dialog = within(await canvas.findByRole("alertdialog"));
    await expect(dialog.getByRole("list")).toHaveTextContent(
      "Wait · 10 minutes to 5 minutes"
    );
    await userEvent.click(dialog.getByRole("button", { name: "Save" }));
    await expect(
      await canvas.findByRole("button", { name: "Edit" })
    ).toBeVisible();
    await expect(
      await canvas.findByRole("article", { name: /^Wait: 5 minutes/u })
    ).toBeVisible();
    await expect(
      canvas.getByRole("switch", { name: "Automatic Runs" })
    ).not.toBeChecked();
  },
};

export const DuplicateBeforeSaving: ApplicationStory = {
  parameters: { appPath: `/automations/${hallwayAutomationId}` },
  play: async ({ canvas, canvasElement, loaded, userEvent }) => {
    await userEvent.click(
      await canvas.findByRole("button", { name: "More actions" })
    );
    await userEvent.click(
      await within(canvasElement.ownerDocument.body).findByRole("menuitem", {
        name: "Duplicate",
      })
    );
    const name = "Copy of Hallway light at dusk";
    await canvas.findByRole("heading", { level: 1, name });
    await expect(pathOf({ loaded })).toBe("/automations/new");
    const afterSave = canvas.getByRole("switch", {
      name: "Turn on after saving",
    });
    await expect(afterSave).not.toBeChecked();
    await userEvent.click(
      await canvas.findByRole("button", { name: "Automation settings" })
    );
    await expect(await canvas.findByText("Off")).toBeVisible();
    await userEvent.click(canvas.getByRole("button", { name: "Save" }));
    await waitFor(() =>
      expect(pathOf({ loaded })).toMatch(/^\/automations\/aut_01950000-/u)
    );
    await expect(
      await canvas.findByRole("switch", { name: "Automatic Runs" })
    ).not.toBeChecked();
    await expect(canvas.getByRole("heading", { level: 1, name })).toBeVisible();
  },
};

/** Save as a new Automation opens the copy's own page. */
export const SaveAsNewShowsTheCopy: ApplicationStory = {
  parameters: { appPath: `/automations/${hallwayAutomationId}` },
  play: async ({ canvas, canvasElement, loaded, userEvent }) => {
    await userEvent.click(await canvas.findByRole("button", { name: "Edit" }));
    await canvas.findByText("Editing · no changes yet");
    await userEvent.click(canvas.getByRole("button", { name: "More actions" }));
    await userEvent.click(
      await within(canvasElement.ownerDocument.body).findByRole("menuitem", {
        name: "Save as a new Automation",
      })
    );
    await waitFor(() =>
      expect(pathOf({ loaded })).toMatch(/^\/automations\/aut_01950000-/u)
    );
    // The page changes under the same name, so wait for the copy's to settle.
    await waitFor(() =>
      expect(
        canvas.getByRole("heading", { level: 1, name: "Hallway light at dusk" })
      ).toBeVisible()
    );
  },
};

/** A Run link draws the selected Run until Close History restores the plan. */
export const RunLinkDrawsTheRun: ApplicationStory = {
  parameters: {
    appPath: `/automations/${goodnightAutomationId}?history_id=${goodnightLockFailedId}`,
  },
  play: async ({ canvas, canvasElement, loaded, userEvent }) => {
    await waitFor(() =>
      expect(summaryText(canvasElement)).toMatch(
        /^Nov 4, 10:30\sPM · Failed at “Lock Front door \(Front door lock\)”/u
      )
    );
    const row = canvasElement.querySelector(
      `[data-entry-id="${goodnightLockFailedId}"] > button`
    );
    await expect(row).toHaveAttribute("aria-pressed", "true");
    await expect(
      canvas.queryByRole("button", { name: "Show the plan" })
    ).toBeNull();
    await userEvent.click(
      canvas.getByRole("button", { name: "Close History" })
    );
    await waitFor(() =>
      expect(pathOf({ loaded })).toBe(`/automations/${goodnightAutomationId}`)
    );
    await expect(summaryText(canvasElement)).toBeUndefined();
    await expect(canvas.queryByRole("region", { name: "History" })).toBeNull();
  },
};

/** Run now starts a Run and selects it, so it draws as it goes. */
export const RunNowSelectsTheRun: ApplicationStory = {
  parameters: {
    ...graphWithHallwayLamp(idleHallwayLamp),
    appPath: `/automations/${hallwayAutomationId}`,
    householdScenario: {
      history: {
        [hallwayAutomationId]: hallwayWeek.filter(
          (entry) => entry.id !== hallwayRunningId
        ),
      },
    },
  },
  play: async ({ canvas, canvasElement, loaded, userEvent }) => {
    const newId = "arn_01950000-0000-7000-8000-000000000001";
    await userEvent.click(
      await canvas.findByRole("button", { name: "History" })
    );
    await userEvent.click(
      await canvas.findByRole("button", { name: "Run now" })
    );
    await expect(await canvas.findByText("Run started.")).toBeVisible();
    await expect(await canvas.findByText("Yes · was off")).toBeVisible();
    await waitFor(() =>
      expect(pathOf({ loaded })).toBe(
        `/automations/${hallwayAutomationId}?history_id=${newId}`
      )
    );
    const history = await canvas.findByRole("region", { name: "History" });
    await waitFor(() => {
      const entry = history.querySelector<HTMLElement>(
        `[data-slot="timeline-item"][data-entry-id="${newId}"]`
      );
      if (!entry) {
        throw new Error(`Missing new Run ${newId}`);
      }
      const row = within(entry).getByRole("button", { pressed: true });
      expect(row).toHaveAccessibleName("Today, Running Manual 5:00 AM <1s");
    });
    await waitFor(() =>
      expect(summaryText(canvasElement)).toMatch(
        /^Started by hand · 5:00\sAM · Running\. 0 of 4 steps so far\.$/u
      )
    );
  },
};

/** A busy Automation keeps its existing Run and leaves the plan selected. */
export const RunNowWhileBusy: ApplicationStory = {
  parameters: { appPath: `/automations/${hallwayAutomationId}` },
  play: async ({ canvas, canvasElement, loaded, userEvent }) => {
    await userEvent.click(
      await canvas.findByRole("button", { name: "Run now" })
    );
    await expect(
      await canvas.findByText("It's already running, so no new Run started.")
    ).toBeVisible();
    await userEvent.click(canvas.getByRole("button", { name: "History" }));
    const history = await canvas.findByRole("region", { name: "History" });
    const row = await within(history).findByRole("button", {
      name: /Running/u,
      pressed: false,
    });
    await expect(row.closest("[data-entry-id]")).toHaveAttribute(
      "data-entry-id",
      hallwayRunningId
    );
    await expect(pathOf({ loaded })).toBe(
      `/automations/${hallwayAutomationId}`
    );
    await expect(summaryText(canvasElement)).toBeUndefined();
    await expect(canvas.queryByText("Run started.")).toBeNull();
  },
};

/** Turning automatic Runs off and on again, through the definition's revision. */
export const TurnOffAndOn: ApplicationStory = {
  parameters: { appPath: `/automations/${hallwayAutomationId}` },
  play: async ({ canvas, canvasElement, userEvent }) => {
    const toggle = await within(canvasElement.ownerDocument.body).findByRole(
      "switch",
      { name: "Automatic Runs" }
    );
    await expect(toggle).toBeChecked();
    await userEvent.click(toggle);
    await expect(
      await canvas.findByText("runs only by hand", { exact: false })
    ).toBeVisible();
    await waitFor(() => expect(toggle).toBeEnabled());
    await expect(toggle).not.toBeChecked();
    await userEvent.click(toggle);
    await waitFor(() => expect(toggle).toBeChecked());
    await waitFor(() => expect(toggle).toBeEnabled());
  },
};

/** Remove asks first, then returns to the list without it. */
export const RemoveReturnsToTheList: ApplicationStory = {
  parameters: { appPath: `/automations/${hallwayAutomationId}` },
  play: async ({ canvas, canvasElement, loaded, userEvent }) => {
    await userEvent.click(
      await canvas.findByRole("button", { name: "More actions" })
    );
    const body = within(canvasElement.ownerDocument.body);
    await userEvent.click(
      await body.findByRole("menuitem", { name: "Remove…" })
    );
    const dialog = body.getByRole("alertdialog", {
      name: "Remove this Automation?",
    });
    await waitFor(() =>
      expect(
        within(dialog).getByRole("button", { name: "Cancel" })
      ).toHaveFocus()
    );
    await userEvent.click(
      within(dialog).getByRole("button", { name: "Remove Automation" })
    );
    await waitFor(() => expect(pathOf({ loaded })).toBe("/automations"));
    await expect(
      await canvas.findByRole("link", { name: "Goodnight routine" })
    ).toBeVisible();
    await expect(
      canvas.queryByRole("link", { name: "Hallway light at dusk" })
    ).not.toBeInTheDocument();
  },
};

/** On a phone, History opens as a sheet; choosing a Run closes it and draws it. */
export const PhoneGraphAndHistory: ApplicationStory = {
  globals: { viewport: { value: "phone", isRotated: false } },
  parameters: { appPath: `/automations/${hallwayAutomationId}` },
  play: async ({ canvas, canvasElement, userEvent }) => {
    await userEvent.click(
      await canvas.findByRole("button", { name: "History" })
    );
    const row = await waitFor(() => {
      const found = canvasElement.ownerDocument.querySelector<HTMLElement>(
        `[data-entry-id="${hallwayFailedId}"] > button`
      );
      if (!found) {
        throw new Error("No failed row yet");
      }
      return found;
    });
    await userEvent.click(row);
    await waitFor(() =>
      expect(
        within(canvasElement.ownerDocument.body).queryByRole("dialog")
      ).toBeNull()
    );
    await waitFor(() =>
      expect(summaryText(canvasElement)).toMatch(/· Failed at/u)
    );
    await expectNoHorizontalOverflow(canvasElement);
  },
};
