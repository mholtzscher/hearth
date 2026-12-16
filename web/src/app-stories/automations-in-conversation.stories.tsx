import type { Meta } from "@storybook/react-vite";
import { http, HttpResponse } from "msw";
import { expect } from "storybook/test";

import { applicationMeta } from "../../.storybook/application";
import type {
  ApplicationContext,
  ApplicationStory,
} from "../../.storybook/application";
import { conversationPath } from "../../.storybook/application-fixtures";
import { automationId } from "../../.storybook/automation-fixtures";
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
  path: string
) => {
  await userEvent.click(await canvas.findByRole("button", { name: "Open" }));
  await expect(
    await canvas.findByRole("heading", { name, level: 1 })
  ).toBeVisible();
  await expect(loaded.router.state.location.pathname).toBe(path);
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
    await openAutomation(context, "Hallway light at dusk", savedPath);
    await expect(
      context.canvas.getByRole("button", { name: "Edit" })
    ).toBeVisible();
  },
};
