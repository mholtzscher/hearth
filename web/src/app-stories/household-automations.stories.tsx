import type { Meta } from "@storybook/react-vite";
import { expect, waitFor, within } from "storybook/test";

import { applicationMeta } from "../../.storybook/application";
import type {
  ApplicationContext,
  ApplicationStory,
} from "../../.storybook/application";
import { createApplicationHandlers } from "../../.storybook/application-fixtures";
import { automationGraphHandlers } from "../../.storybook/automation-graph-fixtures";
import {
  goodnightLockFailedId,
  hallwayFailedId,
} from "../../.storybook/automation-history-fixtures";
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
  parameters: { ...applicationMeta.parameters, appPath: "/automations" },
  argTypes: applicationMeta.argTypes,
  loaders: applicationMeta.loaders,
  beforeEach: ({ msw, loaded }) => {
    // The household handlers come first, so they answer before the generic ones.
    msw.use(
      ...householdAutomationHandlers(),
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
    // Each card's latest outcome, in household time.
    await expect(
      await canvas.findByText(/^Ran yesterday at 11:12\sPM$/u)
    ).toBeVisible();
    await expect(
      canvas.getAllByText(/^Running, started today at \d+:\d{2}\sAM$/u)
    ).toHaveLength(2);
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
    await userEvent.click(canvas.getByRole("button", { name: "Save" }));
    await expect(
      await canvas.findByRole("button", { name: "Edit" })
    ).toBeVisible();
    await expect(
      await canvas.findByRole("article", { name: /^Wait: Wait 5 minutes/u })
    ).toBeVisible();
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
      await within(canvasElement.ownerDocument.body).findByRole("button", {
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

/** A Run link opens the page with that Run selected and drawn. */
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
    await userEvent.click(
      canvas.getByRole("button", { name: "Show the plan" })
    );
    await waitFor(() =>
      expect(pathOf({ loaded })).toBe(`/automations/${goodnightAutomationId}`)
    );
    await expect(summaryText(canvasElement)).toBeUndefined();
  },
};

/** Run now starts a Run and selects it, so it draws as it goes. */
export const RunNowSelectsTheRun: ApplicationStory = {
  parameters: { appPath: `/automations/${hallwayAutomationId}` },
  play: async ({ canvas, canvasElement, loaded, userEvent }) => {
    await userEvent.click(
      await canvas.findByRole("button", { name: "Run now" })
    );
    await expect(await canvas.findByText("Run started.")).toBeVisible();
    await waitFor(() => expect(pathOf({ loaded })).toMatch(/history_id=arn_/u));
    await waitFor(() =>
      expect(summaryText(canvasElement)).toMatch(/· Running/u)
    );
  },
};

/** Turning automatic Runs off and on again, through the definition's revision. */
export const TurnOffAndOn: ApplicationStory = {
  parameters: { appPath: `/automations/${hallwayAutomationId}` },
  play: async ({ canvas, canvasElement, userEvent }) => {
    await userEvent.click(
      await canvas.findByRole("button", { name: "More actions" })
    );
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
    await userEvent.click(await body.findByRole("button", { name: "Remove…" }));
    const dialog = body.getByRole("dialog", {
      name: "Remove this Automation?",
    });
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
