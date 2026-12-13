import type { Meta } from "@storybook/react-vite";
import { expect, waitFor, within } from "storybook/test";

import { applicationMeta } from "../../.storybook/application";
import type { ApplicationStory } from "../../.storybook/application";
import { entityId } from "../../.storybook/fixtures";
import { expectNoHorizontalOverflow } from "../../.storybook/play";
import App from "../app";

const meta = {
  title: "Application/Development",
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

/** The phone toolbar keeps page switching, Entity jump, and diagnostics reachable. */
export const PhoneDevelopmentNavigation: ApplicationStory = {
  parameters: { appPath: "/devices" },
  globals: { viewport: { value: "phone", isRotated: false } },
  play: async ({ canvas, canvasElement, loaded, userEvent }) => {
    await expect(
      await canvas.findByRole("cell", { name: "Weather station" })
    ).toBeVisible();
    const pages = canvas.getByRole("combobox", { name: "Development page" });
    await expect(pages).toHaveTextContent(/^Devices$/u);
    await expect(loaded.router.state.location.pathname).toBe("/devices");
    await userEvent.click(pages);
    await userEvent.click(
      await canvas.findByRole("option", { name: "Entities" })
    );
    await expect(
      await canvas.findByRole("heading", { name: "Entities", level: 1 })
    ).toBeVisible();
    await expect(pages).toHaveTextContent(/^Entities$/u);
    await expect(loaded.router.state.location.pathname).toBe("/entities");
    const jump = canvas.getByRole("textbox", { name: "Jump to entity id" });
    await userEvent.type(jump, `${entityId(4)}{Enter}`);
    await expect(
      await canvas.findByRole("heading", { name: "Office plug", level: 1 })
    ).toBeVisible();
    await expect(pages).toHaveTextContent(/^Entities detail$/u);
    await expect(loaded.router.state.location.pathname).toBe(
      `/entities/${entityId(4)}`
    );
    const settings = canvas.getByRole("button", {
      name: "Connection settings",
    });
    await userEvent.click(settings);
    const settingsPanel = within(
      await canvas.findByRole("dialog", { name: "Connection settings" })
    );
    await expect(await settingsPanel.findByText("healthz: ok")).toBeVisible();
    await expect(await settingsPanel.findByText("readyz: ready")).toBeVisible();
    await userEvent.keyboard("{Escape}");
    await waitFor(() => expect(settings).toHaveFocus());
    await expectNoHorizontalOverflow(canvasElement);
  },
};

export const PhoneDevelopmentReturnToList: ApplicationStory = {
  parameters: { appPath: `/entities/${entityId(4)}` },
  globals: { viewport: { value: "phone", isRotated: false } },
  play: async ({ canvas, canvasElement, loaded, userEvent }) => {
    await expect(
      await canvas.findByRole("heading", { name: "Office plug", level: 1 })
    ).toBeVisible();
    const pages = canvas.getByRole("combobox", { name: "Development page" });
    await expect(pages).toHaveTextContent(/^Entities detail$/u);
    await expect(loaded.router.state.location.pathname).toBe(
      `/entities/${entityId(4)}`
    );
    await userEvent.click(pages);
    await expect(
      await canvas.findByRole("option", { name: "Entities detail" })
    ).toHaveAttribute("aria-disabled", "true");
    await userEvent.click(
      await canvas.findByRole("option", { name: "Entities" })
    );
    await expect(
      await canvas.findByRole("heading", { name: "Entities", level: 1 })
    ).toBeVisible();
    await expect(
      await canvas.findByRole("cell", { name: "Office plug" })
    ).toBeVisible();
    await expect(pages).toHaveTextContent(/^Entities$/u);
    await expect(loaded.router.state.location.pathname).toBe("/entities");
    await expectNoHorizontalOverflow(canvasElement);
  },
};

export const DevelopmentConnectionSettings: ApplicationStory = {
  parameters: { appPath: "/devices" },
  play: async ({ canvas, userEvent }) => {
    await expect(
      await canvas.findByRole("heading", { name: "Devices" })
    ).toBeVisible();
    const trigger = canvas.getByRole("button", { name: "Connection settings" });
    await userEvent.click(trigger);
    const settingsPanel = within(
      await canvas.findByRole("dialog", { name: "Connection settings" })
    );
    await waitFor(() =>
      expect(
        settingsPanel.getByRole("textbox", { name: "hearthd base URL" })
      ).toBeVisible()
    );
    await expect(
      settingsPanel.getByRole("link", { name: "Open OpenAPI JSON" })
    ).toHaveAttribute("href", "/openapi.json");
    await userEvent.keyboard("{Escape}");
    await waitFor(() => expect(trigger).toHaveFocus());
  },
};
