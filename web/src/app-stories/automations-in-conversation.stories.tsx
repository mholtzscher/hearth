import type { Meta } from "@storybook/react-vite";
import { http, HttpResponse } from "msw";
import { expect, within } from "storybook/test";

import { applicationMeta } from "../../.storybook/application";
import type {
  ApplicationContext,
  ApplicationStory,
} from "../../.storybook/application";
import {
  automationArtifacts,
  conversationId,
  conversationPath,
} from "../../.storybook/application-fixtures";
import { automation, automationId } from "../../.storybook/automation-fixtures";
import { fixtureNow } from "../../.storybook/fixtures";
import { expectNoHorizontalOverflow } from "../../.storybook/play";
import App from "../app";

const meta = {
  title: "Application/Automations/In conversation",
  component: App,
  tags: ["ai-generated", "!autodocs"],
  decorators: applicationMeta.decorators,
  parameters: applicationMeta.parameters,
  argTypes: applicationMeta.argTypes,
  loaders: applicationMeta.loaders,
  beforeEach: applicationMeta.beforeEach,
  render: (_args, { loaded }) => <App router={loaded.router} />,
} satisfies Meta<typeof App>;
export default meta;

const openAutomation = async (
  { canvas, loaded, userEvent }: ApplicationContext,
  name: string,
  path: string,
  action = "Review and save"
) => {
  await userEvent.click(await canvas.findByRole("button", { name: action }));
  await expect(
    await canvas.findByRole("heading", { name, level: 1 })
  ).toBeVisible();
  await expect(loaded.router.state.location.pathname).toBe(path);
  await expect(loaded.router.state.location.search).toBe(
    `?conversation=${conversationId}`
  );
  await expect(
    await canvas.findByRole("link", { name: "Open conversation full-page" })
  ).toHaveAttribute("href", conversationPath);
  await expect(
    await canvas.findByText("Here is the hallway Automation.")
  ).toBeVisible();
  await expect(canvas.queryByRole("button", { name: action })).toBeNull();
};

export const OpenCreateInEditor: ApplicationStory = {
  parameters: {
    appPath: conversationPath,
    applicationScenario: { messages: "automation-create" },
  },
  play: async (context) => {
    await openAutomation(context, "Hallway light at dusk", "/automations/new");
    await expect(
      context.canvas.getByRole("button", { name: "Save" })
    ).toBeEnabled();
  },
};

/** A saved conversation tag alone does not identify a later proposal as saved. */
export const AnotherCreateInConversation: ApplicationStory = {
  parameters: OpenCreateInEditor.parameters,
  beforeEach: () => {
    const key = JSON.stringify(["hearth.automation", "", conversationId]);
    const previous = localStorage.getItem(key);
    localStorage.setItem(key, automationId);
    return () => {
      if (previous === null) {
        localStorage.removeItem(key);
      } else {
        localStorage.setItem(key, previous);
      }
    };
  },
  play: async (context) => {
    await expect(
      await context.canvas.findByText("New Automation · not saved")
    ).toBeVisible();
    await openAutomation(context, "Hallway light at dusk", "/automations/new");
  },
};

export const OpenOnPhone: ApplicationStory = {
  globals: { viewport: { value: "phone", isRotated: false } },
  parameters: {
    appPath: conversationPath,
    applicationScenario: { messages: "automation-create" },
  },
  play: async (context) => {
    await openAutomation(context, "Hallway light at dusk", "/automations/new");
    const { canvasElement } = context;
    const body = within(canvasElement.ownerDocument.body);
    await expect(
      await body.findByRole("radio", { name: "Chat" })
    ).toBeChecked();
    await expectNoHorizontalOverflow(canvasElement);
  },
};

const savedPath = `/automations/${automationId}`;
const emptyHistory = ({ msw }: ApplicationContext) => {
  msw.use(
    http.get(`/v1/automations/${automationId}/history`, () =>
      HttpResponse.json({ items: [], next_cursor: null })
    )
  );
};

export const OpenReplacement: ApplicationStory = {
  parameters: {
    appPath: conversationPath,
    applicationScenario: { messages: "automation-replace" },
  },
  beforeEach: emptyHistory,
  play: async (context) => {
    await openAutomation(context, "Hallway light before dinner", savedPath);
    const { canvas, userEvent } = context;
    await userEvent.click(canvas.getByRole("button", { name: "Save" }));
    await expect(
      await canvas.findByRole("alertdialog", {
        name: "Save 2 changes to Hallway light at dusk?",
      })
    ).toBeVisible();
    await expect(
      canvas.getByTitle("When · Every day at 6:00 PM to Every day at 5:00 PM")
    ).toBeVisible();
    await userEvent.keyboard("{Escape}");
    await expect(canvas.getByRole("button", { name: "Save" })).toHaveFocus();
  },
};

export const OpenSavedReference: ApplicationStory = {
  parameters: {
    appPath: conversationPath,
    applicationScenario: { messages: "automation-reference" },
  },
  beforeEach: emptyHistory,
  play: async (context) => {
    await openAutomation(context, "Hallway light at dusk", savedPath, "Open");
    await expect(
      context.canvas.getByRole("button", { name: "Edit" })
    ).toBeVisible();
  },
};

export const ReloadConversation: ApplicationStory = {
  parameters: {
    appPath: `${savedPath}?conversation=${conversationId}`,
    applicationScenario: { messages: "automation-replace" },
  },
  beforeEach: (context) => {
    emptyHistory(context);
    context.msw.use(
      http.get("/v1/agent/conversations", () =>
        HttpResponse.json({
          conversations: [
            {
              id: "newer",
              created_at: fixtureNow,
              preview: "Another discussion",
              message_count: 2,
              automation: {
                automation_id: automationId,
                name: "Hallway light at dusk",
              },
            },
          ],
        })
      )
    );
  },
  play: async ({ canvas }) => {
    await expect(
      await canvas.findByText("Here is the hallway Automation.")
    ).toBeVisible();
    await expect(
      canvas.getByRole("link", { name: "Open conversation full-page" })
    ).toHaveAttribute("href", conversationPath);
    await expect(canvas.getByRole("button", { name: "Edit" })).toBeVisible();
  },
};

export const FirstSaveFromConversation: ApplicationStory = {
  parameters: {
    appPath: conversationPath,
    applicationScenario: { messages: "automation-create" },
  },
  beforeEach: (context) => {
    emptyHistory(context);
    const key = JSON.stringify(["hearth.automation", "", conversationId]);
    const artifactKey = JSON.stringify([
      "hearth.automation",
      "",
      conversationId,
      automationArtifacts.create.artifact_id,
    ]);
    const previous = [key, artifactKey].map(
      (k) => [k, localStorage.getItem(k)] as const
    );
    localStorage.removeItem(key);
    localStorage.removeItem(artifactKey);
    context.msw.use(
      http.post("/v1/automations", () =>
        HttpResponse.json(automation, { status: 201 })
      )
    );
    return () => {
      for (const [storageKey, value] of previous) {
        if (value === null) {
          localStorage.removeItem(storageKey);
        } else {
          localStorage.setItem(storageKey, value);
        }
      }
    };
  },
  play: async (context) => {
    const { canvas, userEvent } = context;
    await openAutomation(context, "Hallway light at dusk", "/automations/new");
    await userEvent.click(canvas.getByRole("button", { name: "Save" }));
    await canvas.findByRole("button", { name: "Edit" });
    await expect(context.loaded.router.state.location.search).toBe(
      `?conversation=${conversationId}`
    );
    await expect(
      await canvas.findByText("Saved as Hallway light at dusk")
    ).toBeVisible();
    await expect(canvas.queryByText("Unsaved draft")).toBeNull();
    await userEvent.click(
      canvas.getByRole("link", { name: "Open conversation full-page" })
    );
    await canvas.findByRole("button", { name: "Open" });
    await openAutomation(context, "Hallway light at dusk", savedPath, "Open");
    await expect(
      await canvas.findByRole("button", { name: "Edit" })
    ).toBeVisible();
  },
};
