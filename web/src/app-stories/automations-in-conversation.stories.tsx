import type { Meta } from "@storybook/react-vite";
import { http, HttpResponse } from "msw";
import { expect, waitFor, within } from "storybook/test";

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

const openSavedAutomationEditor = async ({
  canvas,
  userEvent,
}: ApplicationContext) => {
  await userEvent.click(
    await canvas.findByRole("link", { name: "Development" })
  );
  const development = within(
    await canvas.findByRole("navigation", { name: "Hearth Debug" })
  );
  await userEvent.click(
    await development.findByRole("link", { name: "Automations" })
  );
  await userEvent.click(
    await canvas.findByRole("link", { name: "Open Hallway light at dusk" })
  );
  await userEvent.click(
    await canvas.findByRole("button", { name: "Edit Automation" })
  );
  return within(
    await canvas.findByRole("region", { name: "Automation canvas" })
  );
};

const openAutomationPreview = async (
  { canvas, userEvent }: ApplicationContext,
  name: string,
  status: "· Saved" | "· Unsaved changes"
) => {
  const log = within(await canvas.findByRole("log"));
  await expect(
    await log.findByRole("heading", { name, level: 4 })
  ).toBeVisible();
  await userEvent.click(log.getByRole("button", { name: "Open in canvas" }));
  await expect(
    await log.findByRole("button", { name: "Showing in canvas" })
  ).toBeVisible();
  const automationCanvas = await canvas.findByRole("region", {
    name: "Automation canvas",
  });
  await waitFor(() => expect(automationCanvas).toBeVisible());
  const editor = within(automationCanvas);
  await expect(
    await editor.findByRole("heading", { name, level: 2 })
  ).toBeVisible();
  await expect(editor.getByText(status)).toBeVisible();
};

export const AutomationShowingInCanvas: ApplicationStory = {
  parameters: {
    appPath: conversationPath,
    applicationScenario: { messages: "automation-create" },
  },
  play: (context) =>
    openAutomationPreview(
      context,
      "Hallway light at dusk",
      "· Unsaved changes"
    ),
};

export const OpenCreateInEditor: ApplicationStory = {
  parameters: {
    appPath: conversationPath,
    applicationScenario: { messages: "automation-create" },
  },
  play: async ({ canvas, loaded, userEvent }) => {
    await userEvent.click(
      await canvas.findByRole("button", { name: "Open in editor" })
    );
    await expect(
      await canvas.findByRole("heading", {
        name: "Hallway light at dusk",
        level: 1,
      })
    ).toBeVisible();
    await expect(loaded.router.state.location.pathname).toBe(
      "/automations/new"
    );
    await expect(canvas.getByRole("button", { name: "Save" })).toBeEnabled();
  },
};

export const ReplacementInCanvas: ApplicationStory = {
  parameters: {
    appPath: conversationPath,
    applicationScenario: { messages: "automation-replace" },
  },
  play: (context) =>
    openAutomationPreview(
      context,
      "Hallway light before dinner",
      "· Unsaved changes"
    ),
};

export const SavedReferenceInCanvas: ApplicationStory = {
  parameters: {
    appPath: conversationPath,
    applicationScenario: { messages: "automation-reference" },
  },
  play: (context) =>
    openAutomationPreview(context, "Hallway light at dusk", "· Saved"),
};

export const CloseUnchangedAutomationFromDetail: ApplicationStory = {
  parameters: {
    appPath: conversationPath,
    applicationScenario: { messages: "automation-reference" },
  },
  beforeEach: ({ msw }) => {
    msw.use(
      http.get(`/v1/automations/${automationId}/history`, () =>
        HttpResponse.json({ items: [], next_cursor: null })
      )
    );
  },
  play: async (context) => {
    const editor = await openSavedAutomationEditor(context);
    await context.userEvent.click(
      editor.getByRole("button", { name: "Close Automation" })
    );
    await expect(
      await context.canvas.findByRole("button", { name: "Edit Automation" })
    ).toBeVisible();
    await expect(
      context.canvas.queryByRole("region", { name: "Automation canvas" })
    ).not.toBeInTheDocument();
  },
};

const openAutomationName = async (
  { userEvent }: ApplicationContext,
  editor: ReturnType<typeof within>
) => {
  await userEvent.click(
    await editor.findByRole("button", { name: "Automation settings" })
  );
  const name = await editor.findByRole(
    "textbox",
    { name: "Name" },
    { timeout: 3000 }
  );
  await waitFor(() => expect(name).toBeVisible());
  return name;
};

export const ReturnToEditing: ApplicationStory = {
  parameters: CloseUnchangedAutomationFromDetail.parameters,
  beforeEach: CloseUnchangedAutomationFromDetail.beforeEach,
  play: async (context) => {
    const editor = await openSavedAutomationEditor(context);
    await openAutomationName(context, editor);
    await context.userEvent.click(
      editor.getByRole("button", { name: "Done editing" })
    );
    await context.userEvent.click(
      await editor.findByRole("button", { name: "Edit" })
    );
    const settings = await editor.findByRole("button", {
      name: "Automation settings",
    });
    await expect(settings).toHaveAttribute("aria-expanded", "false");
    await expect(editor.queryByRole("textbox", { name: "Name" })).toBeNull();
    await openAutomationName(context, editor);
    await context.userEvent.click(
      editor.getByRole("button", { name: "Close" })
    );
    await expect(settings).toHaveFocus();
  },
};

export const DiscardAutomationFromDetail: ApplicationStory = {
  parameters: {
    appPath: conversationPath,
    applicationScenario: { messages: "automation-reference" },
  },
  beforeEach: ({ msw }) => {
    msw.use(
      http.get(`/v1/automations/${automationId}/history`, () =>
        HttpResponse.json({ items: [], next_cursor: null })
      )
    );
  },
  play: async (context) => {
    const editor = await openSavedAutomationEditor(context);
    const name = await openAutomationName(context, editor);
    await context.userEvent.clear(name);
    await context.userEvent.type(name, "Changed hallway");
    await context.userEvent.click(
      editor.getByRole("button", { name: "Close Automation" })
    );
    const body = within(context.canvasElement.ownerDocument.body);
    const dialog = within(
      await body.findByRole("alertdialog", { name: "Keep your changes?" })
    );
    await context.userEvent.click(
      dialog.getByRole("button", { name: "Discard" })
    );
    await expect(
      await context.canvas.findByRole("button", { name: "Edit Automation" })
    ).toBeVisible();
    await expect(
      body.queryByRole("alertdialog", { name: "Keep your changes?" })
    ).not.toBeInTheDocument();
    await context.userEvent.click(
      context.canvas.getByRole("button", { name: "Edit Automation" })
    );
    const reopened = within(
      await context.canvas.findByRole("region", { name: "Automation canvas" })
    );
    await expect(await openAutomationName(context, reopened)).toHaveValue(
      "Hallway light at dusk"
    );
  },
};
