import type { Meta } from "@storybook/react-vite";
import { createMemoryRouter, Outlet, useLocation } from "react-router-dom";
import { expect, waitFor, within } from "storybook/test";

import { applicationMeta, editTitle } from "../../.storybook/application";
import type { ApplicationStory } from "../../.storybook/application";
import {
  conversationPrompt,
  conversationReply,
  dashboardPath,
} from "../../.storybook/application-fixtures";
import { expectNoHorizontalOverflow } from "../../.storybook/play";
import App, { appRoutes } from "../app";

const StoryShell = () => {
  if (useLocation().pathname === "/broken-shell") {
    throw new Error("Private shell error");
  }
  return appRoutes[0].element;
};

const StoryPage = () => {
  if (useLocation().search === "?fail") {
    throw new Error("Private page error");
  }
  return <Outlet />;
};

const failureRouter = (path: string) => {
  const [root] = appRoutes;
  const pages = root.children?.[0];
  return createMemoryRouter(
    [
      {
        ...root,
        index: false,
        element: <StoryShell />,
        children: [
          {
            ...pages,
            index: false,
            element: <StoryPage />,
            children: [
              ...(pages?.children ?? []),
              {
                path: "missing-chunk",
                lazy: () =>
                  Promise.reject(
                    new TypeError(
                      "Failed to fetch dynamically imported module: private-module"
                    )
                  ),
              },
            ],
          },
        ],
      },
    ],
    { initialEntries: [path] }
  );
};

const meta = {
  title: "Application/Navigation",
  component: App,
  tags: ["ai-generated", "!autodocs"],
  decorators: applicationMeta.decorators,
  parameters: applicationMeta.parameters,
  argTypes: applicationMeta.argTypes,
  loaders: [
    (context) =>
      context.parameters.routeFailure
        ? { router: failureRouter(context.parameters.appPath) }
        : applicationMeta.loaders[0](context),
  ],
  beforeEach: applicationMeta.beforeEach,
  render: (_args, { loaded }) => <App router={loaded.router} />,
} satisfies Meta<typeof App>;
export default meta;

const expectSidebarNewTreatment = async (button: HTMLElement) => {
  const style = getComputedStyle(button);
  await expect(style.height).toBe("44px");
  await expect(style.borderRadius).toBe("8px");
  await expect(style.backgroundColor).toBe("rgb(12, 12, 12)");
  await expect(style.borderColor).toBe("rgb(31, 31, 31)");
};

export const DesktopHome: ApplicationStory = {
  play: async ({ canvas }) => {
    await expect(
      await canvas.findByText("Ready", { exact: true })
    ).toBeVisible();
    await expect(
      canvas.getByRole("heading", { name: "What would make home feel better?" })
    ).toBeVisible();
    await expect(
      canvas.getByRole("textbox", { name: "Ask Hearth" })
    ).toBeEnabled();
    await expect(
      canvas.getByRole("navigation", { name: "Main navigation" })
    ).toBeVisible();
    const sidebar = within(
      canvas.getByRole("complementary", { name: "Hearth navigation" })
    );
    await expectSidebarNewTreatment(
      sidebar.getByRole("button", { name: "New conversation" })
    );
  },
};

export const PhoneNavigation: ApplicationStory = {
  name: "Motion · Phone navigation drawer",
  tags: ["motion"],
  globals: { viewport: { value: "phone", isRotated: false } },
  play: async ({ canvas, canvasElement, userEvent }) => {
    const menu = await canvas.findByRole("button", { name: "Open navigation" });
    const title = canvasElement.querySelector('[data-slot="phone-bar-title"]');
    await expect(title).toBeVisible();
    await expect(title).toHaveTextContent("Home");
    await userEvent.click(menu);
    const close = canvas.getByRole("button", { name: "Close navigation" });
    await expect(close).toHaveFocus();
    await waitFor(() =>
      expect(
        canvas.getByRole("complementary", { name: "Hearth navigation" })
      ).toBeVisible()
    );
    const sidebar = within(
      canvas.getByRole("complementary", { name: "Hearth navigation" })
    );
    await expectSidebarNewTreatment(
      sidebar.getByRole("button", { name: "New conversation" })
    );
    await userEvent.keyboard("{Escape}");
    await expect(menu).toHaveFocus();
    await expect(menu).toHaveAttribute("aria-expanded", "false");
    await expectNoHorizontalOverflow(canvasElement);
  },
};

export const TabletRecentDrawer: ApplicationStory = {
  name: "Motion · Tablet Recent drawer",
  tags: ["motion"],
  globals: { viewport: { value: "tablet", isRotated: false } },
  play: async ({ canvas, userEvent }) => {
    // Recent is display:none while the rail drawer is closed; wait for its data before testing focus.
    await canvas.findByText(conversationPrompt);
    const toggle = canvas.getByRole("button", {
      name: "Recent conversation history",
    });
    await userEvent.click(toggle);
    const recent = within(canvas.getByRole("region", { name: "Recent" }));
    const conversation = await recent.findByRole("link", {
      name: conversationPrompt,
    });
    await waitFor(() => expect(conversation).toHaveFocus());
    await userEvent.click(
      recent.getByRole("button", { name: "Close recent conversations" })
    );
    await expect(toggle).toHaveFocus();
    await expect(toggle).toHaveAttribute("aria-expanded", "false");
    await userEvent.click(toggle);
    await waitFor(() => expect(conversation).toBeVisible());
  },
};

export const RecentConversation: ApplicationStory = {
  play: async ({ canvas, userEvent }) => {
    const recent = within(canvas.getByRole("region", { name: "Recent" }));
    const conversation = await recent.findByRole("link", {
      name: conversationPrompt,
    });
    await userEvent.click(conversation);
    await expect(await canvas.findByText(conversationReply)).toBeVisible();
    await expect(conversation).toHaveAttribute("aria-current", "page");
    await userEvent.click(
      canvas.getByRole("button", { name: "New conversation" })
    );
    await expect(
      await canvas.findByRole("heading", {
        name: "What would make home feel better?",
      })
    ).toBeVisible();
    await expect(conversation).not.toHaveAttribute("aria-current");
  },
};

export const ServerNotReady: ApplicationStory = {
  parameters: { applicationScenario: { server: "not-ready" } },
  play: async ({ canvas }) => {
    await expect(
      await canvas.findByText("Not ready", { exact: true })
    ).toBeVisible();
    await expect(
      canvas.getByRole("textbox", { name: "Ask Hearth" })
    ).toBeEnabled();
  },
};

export const PhoneHistorySearch: ApplicationStory = {
  parameters: { applicationScenario: { conversations: "searchable" } },
  globals: { viewport: { value: "phone", isRotated: false } },
  play: async ({ canvas, canvasElement, userEvent }) => {
    await userEvent.click(
      await canvas.findByRole("button", { name: "Open navigation" })
    );
    const recent = within(canvas.getByRole("region", { name: "Recent" }));
    const search = await recent.findByRole("searchbox", {
      name: "Search conversations",
    });
    const navigation = canvas.getByRole("navigation", {
      name: "Main navigation",
    });
    const drawer = within(
      canvas.getByRole("complementary", { name: "Hearth navigation" })
    );
    const newConversation = drawer.getByRole("button", {
      name: "New conversation",
    });
    const serverStatus = canvasElement.querySelector(
      '[data-slot="server-status"]'
    );
    const brand = canvasElement.querySelector('[data-slot="sidebar-brand"]');
    await waitFor(() => expect(navigation).toBeVisible());
    await expect(newConversation).toBeVisible();
    await expect(serverStatus).toBeVisible();
    await expect(brand).toBeVisible();
    await userEvent.click(search);
    await expect(navigation).not.toBeVisible();
    await expect(newConversation).not.toBeVisible();
    await expect(serverStatus).not.toBeVisible();
    await expect(brand).not.toBeVisible();
    await userEvent.type(search, "garden");
    await expect(await recent.findByRole("status")).toHaveTextContent(
      "No conversations match “garden”."
    );
    await userEvent.click(recent.getByRole("heading", { name: "Recent" }));
    await expect(search).not.toHaveFocus();
    await expect(search).toHaveValue("garden");
    await expect(navigation).not.toBeVisible();
    await expect(serverStatus).not.toBeVisible();
    await expect(brand).not.toBeVisible();
    await expect(
      recent.getByText("No conversations match “garden”.")
    ).toBeVisible();
    await expectNoHorizontalOverflow(canvasElement);
  },
};

export const UnknownBookmark: ApplicationStory = {
  parameters: { appPath: "/obsolete/bookmark" },
  globals: { viewport: { value: "phone", isRotated: false } },
  play: async ({ canvas, canvasElement, userEvent }) => {
    await expect(await canvas.findByRole("alert")).toHaveTextContent(
      "Page not found"
    );
    await expectNoHorizontalOverflow(canvasElement);
    const home = canvas.getByRole("link", { name: "Go home" });
    home.focus();
    await userEvent.keyboard("{Enter}");
    await expect(
      await canvas.findByRole("textbox", { name: "Ask Hearth" })
    ).toBeVisible();
  },
};

export const FailedPageWithDraft: ApplicationStory = {
  parameters: { appPath: dashboardPath, routeFailure: true },
  play: async (context) => {
    const { canvas, canvasElement, loaded, userEvent } = context;
    await editTitle(context, "Evening lights");
    await loaded.router.navigate("?fail");
    await expect(await canvas.findByRole("alert")).toHaveTextContent(
      "Could not display this page"
    );
    await expect(
      canvas.getByRole("navigation", { name: "Main navigation" })
    ).toBeVisible();
    await userEvent.click(canvas.getByRole("link", { name: "Go home" }));
    const dialog = await within(canvasElement.ownerDocument.body).findByRole(
      "dialog",
      { name: "Keep your changes?" }
    );
    await userEvent.click(within(dialog).getByRole("button", { name: "Stay" }));
    await expect(canvas.getByRole("link", { name: "Go home" })).toBeVisible();
  },
};

export const FailedChunk: ApplicationStory = {
  parameters: { appPath: "/missing-chunk", routeFailure: true },
  play: async ({ canvas, canvasElement }) => {
    await expect(await canvas.findByRole("alert")).toHaveTextContent(
      "You may lose unsaved changes"
    );
    await expect(
      canvas.getByRole("button", { name: "Reload Hearth" })
    ).toBeEnabled();
    await expect(canvas.getByRole("link", { name: "Go home" })).toBeVisible();
    await expectNoHorizontalOverflow(canvasElement);
  },
};

export const FailedShell: ApplicationStory = {
  parameters: { appPath: "/broken-shell", routeFailure: true },
  play: async ({ canvas, userEvent }) => {
    await expect(await canvas.findByRole("alert")).toHaveTextContent(
      "Could not open Hearth"
    );
    await expect(canvas.queryByRole("navigation")).not.toBeInTheDocument();
    await userEvent.click(canvas.getByRole("link", { name: "Go home" }));
    await expect(
      await canvas.findByRole("navigation", { name: "Main navigation" })
    ).toBeVisible();
  },
};
