import type { Meta } from "@storybook/react-vite";
import { expect, waitFor, within } from "storybook/test";

import {
  applicationMeta,
  editTitle,
  expectSelectedContextFits,
  longSelectedTitle,
} from "../../.storybook/application";
import type {
  ApplicationContext,
  ApplicationStory,
} from "../../.storybook/application";
import {
  conversationPath,
  conversationReply,
  dashboardPath,
} from "../../.storybook/application-fixtures";
import { expectNoHorizontalOverflow } from "../../.storybook/play";
import App from "../app";

const meta = {
  title: "Application/Canvas",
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

export const PhoneCanvas: ApplicationStory = {
  name: "Motion · Phone canvas without travel",
  tags: ["motion"],
  parameters: { appPath: conversationPath },
  globals: { viewport: { value: "phone", isRotated: false } },
  play: async (context) => {
    const { canvas, canvasElement, userEvent } = context;
    await canvas.findByText(conversationReply);
    await userEvent.click(
      canvas.getByRole("button", { name: "Open in canvas" })
    );
    const view = within(
      await canvas.findByRole("region", { name: "View canvas" })
    );
    await waitFor(() =>
      expect(
        view.getByRole("heading", { name: "Morning overview" })
      ).toBeVisible()
    );
    await expect(
      view.queryByRole("button", { name: "Expand" })
    ).not.toBeInTheDocument();
    await expect(
      await view.findByRole("switch", { name: "Hallway lamp power" })
    ).toHaveAttribute("aria-checked", "true");
    const panels = within(
      canvas.getByRole("radiogroup", { name: "Workspace panels" })
    );
    await expect(panels.getByRole("radio", { name: "Canvas" })).toHaveAttribute(
      "aria-checked",
      "true"
    );
    await expect(
      canvasElement.querySelector('[data-slot="phone-bar-title"]')
    ).not.toBeVisible();
    await expectNoHorizontalOverflow(canvasElement);
    await editTitle(context, longSelectedTitle);
    await userEvent.click(panels.getByRole("radio", { name: "Conversation" }));
    await waitFor(() =>
      expect(canvas.getByText(conversationReply)).toBeVisible()
    );
    await expectSelectedContextFits(context);
    await userEvent.click(panels.getByRole("radio", { name: "Canvas" }));
    await expectNoHorizontalOverflow(canvasElement);
  },
};

export const TabletConversationCanvas: ApplicationStory = {
  parameters: { appPath: conversationPath },
  globals: { viewport: { value: "tablet", isRotated: false } },
  play: async ({ canvas, canvasElement, userEvent }) => {
    await expect(await canvas.findByText(conversationReply)).toBeVisible();
    await userEvent.click(
      canvas.getByRole("button", { name: "Open in canvas" })
    );
    const view = within(
      await canvas.findByRole("region", { name: "View canvas" })
    );
    await expect(
      await view.findByRole("heading", { name: "Morning overview" })
    ).toBeVisible();
    await expect(
      await view.findByRole("switch", { name: "Hallway lamp power" })
    ).toHaveAttribute("aria-checked", "true");
    await expectNoHorizontalOverflow(canvasElement);
  },
};

const expandCanvas = async ({ canvas, userEvent }: ApplicationContext) => {
  const expand = canvas.getByRole("button", { name: "Expand" });
  await userEvent.click(expand);
  const expanded = canvas.getByRole("dialog", { name: "View canvas" });
  await expect(expanded).toBeVisible();
  await expect(expanded).toHaveAttribute("aria-modal", "true");
  await expect(expanded).toHaveFocus();
  return { expand, expanded };
};

const collapseCanvas = async (
  { canvas, userEvent }: ApplicationContext,
  expand: HTMLElement
) => {
  await userEvent.keyboard("{Escape}");
  await expect(expand).toHaveFocus();
  await expect(
    canvas.getByRole("region", { name: "View canvas" })
  ).toBeVisible();
};

export const ExpandedCanvas: ApplicationStory = {
  parameters: { appPath: dashboardPath },
  play: async (context) => {
    const { canvas, userEvent } = context;
    await canvas.findByRole("heading", { name: "Morning overview" });
    const { expand, expanded } = await expandCanvas(context);
    const view = within(expanded);
    const edit = view.getByRole("button", { name: "Edit" });
    const temperatures = await view.findByRole("article", {
      name: "Temperatures",
    });
    const source = await within(temperatures).findByRole("button", {
      name: "Source",
    });
    await userEvent.tab();
    await expect(edit).toHaveFocus();
    await userEvent.tab({ shift: true });
    await expect(source).toHaveFocus();
    await userEvent.tab();
    await expect(edit).toHaveFocus();
    await collapseCanvas(context, expand);
    await userEvent.click(expand);
    await expect(
      canvas.getByRole("dialog", { name: "View canvas" })
    ).toBeVisible();
  },
};

/** Invalid editor input lives locally until corrected; expanding must not remount it. */
export const ExpandedCanvasRetainsInvalidInput: ApplicationStory = {
  parameters: { appPath: dashboardPath },
  play: async (context) => {
    const { canvas, userEvent } = context;
    await canvas.findByRole("heading", { name: "Morning overview" });
    await userEvent.click(canvas.getByRole("button", { name: "Edit" }));
    const title = canvas.getByRole("textbox", { name: "Dashboard title" });
    await userEvent.clear(title);
    await expect(title).toHaveAttribute("aria-invalid", "true");
    const { expand, expanded } = await expandCanvas(context);
    await expect(
      within(expanded).getByRole("textbox", { name: "Dashboard title" })
    ).toBe(title);
    await expect(title).toHaveValue("");
    await expect(title).toHaveAttribute("aria-invalid", "true");
    await collapseCanvas(context, expand);
    await expect(canvas.getByRole("textbox", { name: "Dashboard title" })).toBe(
      title
    );
    await expect(title).toHaveValue("");
    await expect(title).toHaveAttribute("aria-invalid", "true");
  },
};

const dismissNestedSource = async (
  { canvas, canvasElement, userEvent }: ApplicationContext,
  expanded: HTMLElement
) => {
  const [source] = within(expanded).getAllByRole("button", {
    name: "Source",
  });
  if (!source) {
    throw new Error("Expected a Source button");
  }
  source.scrollIntoView({ block: "nearest" });
  await userEvent.click(source);
  const body = within(canvasElement.ownerDocument.body);
  await expect(
    await body.findByRole("heading", { name: "Reading details" })
  ).toBeVisible();
  await userEvent.keyboard("{Escape}");
  await waitFor(() =>
    expect(
      body.queryByRole("heading", { name: "Reading details" })
    ).not.toBeInTheDocument()
  );
  await expect(
    canvas.getByRole("dialog", { name: "View canvas" })
  ).toBeVisible();
  await expect(source).toHaveFocus();
};

/** Escape closes a nested Source before closing the expanded canvas. */
export const ExpandedCanvasNestedSource: ApplicationStory = {
  parameters: { appPath: dashboardPath },
  play: async (context) => {
    await context.canvas.findByRole("heading", { name: "Morning overview" });
    const { expand, expanded } = await expandCanvas(context);
    await dismissNestedSource(context, expanded);
    await collapseCanvas(context, expand);
  },
};

/** A nonempty invalid title exposes caret resets that an empty field cannot. */
export const ExpandedCanvasEditorContinuity: ApplicationStory = {
  parameters: { appPath: dashboardPath },
  play: async (context) => {
    const { canvas, userEvent } = context;
    const draft = `${longSelectedTitle} for the entire household`;
    const view = await editTitle(context, draft);
    const region = canvas.getByRole("region", { name: "View canvas" });
    const sidebar = within(
      canvas.getByRole("complementary", { name: "Hearth navigation" })
    );
    const background = sidebar.getByRole("button", {
      name: "New conversation",
    });
    const title = view.getByRole("textbox", { name: "Dashboard title" });
    await userEvent.keyboard("{Home}{ArrowRight}{ArrowRight}");
    const expectDraft = async () => {
      await expect(view.getByRole("textbox", { name: "Dashboard title" })).toBe(
        title
      );
      await expect(title).toHaveValue(draft);
      await expect(title).toHaveAttribute("aria-invalid", "true");
      await expect(title).toHaveProperty("selectionStart", 2);
      await expect(title).toHaveProperty("selectionEnd", 2);
    };
    await expectDraft();
    // Keep the window controls in view so focusing them need not scroll.
    region.scrollTop = 8;
    await expect(region.scrollTop).toBe(8);
    const { expand, expanded } = await expandCanvas(context);
    await expect(expanded).toBe(region);
    await expect(expanded.scrollTop).toBe(8);
    await expectDraft();
    background.focus();
    await expect(expanded).toHaveFocus();
    await dismissNestedSource(context, expanded);
    await expectDraft();
    await expect(background.closest("[inert]")).not.toBeNull();
    // Source is below the editor. Return to the header before collapsing.
    expanded.scrollTop = 12;
    await expect(expanded.scrollTop).toBe(12);
    await collapseCanvas(context, expand);
    await expect(canvas.getByRole("region", { name: "View canvas" })).toBe(
      region
    );
    await expect(region.scrollTop).toBe(12);
    await expectDraft();
    await expect(background.closest("[inert]")).toBeNull();
    background.focus();
    await expect(background).toHaveFocus();
  },
};

/** Leave the view in the reply so navigation to the story doesn't consume Travel. */
export const MotionCanvasTravel: ApplicationStory = {
  name: "Motion · Canvas travel",
  tags: ["motion"],
  parameters: {
    appPath: conversationPath,
    applicationScenario: { messages: "compact-view" },
    docs: {
      description: {
        story:
          "Select Open in canvas, then Close view to replay both directions.",
      },
    },
  },
  play: async ({ canvas }) => {
    await expect(
      await canvas.findByRole("switch", { name: "Hallway lamp power" })
    ).toHaveAttribute("aria-checked", "true");
    await expect(
      await canvas.findByRole("button", { name: "Open in canvas" })
    ).toBeVisible();
  },
};
