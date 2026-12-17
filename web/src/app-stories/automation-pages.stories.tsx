import type { Meta } from "@storybook/react-vite";
import { http, HttpResponse } from "msw";
import { expect, within } from "storybook/test";

import { applicationMeta } from "../../.storybook/application";
import type { ApplicationStory } from "../../.storybook/application";
import { createApplicationHandlers } from "../../.storybook/application-fixtures";
import {
  automationHandlers,
  automationId,
} from "../../.storybook/automation-fixtures";
import { expectNoHorizontalOverflow } from "../../.storybook/play";
import App from "../app";

const meta = {
  title: "Application/Automations/Development",
  component: App,
  tags: ["ai-generated", "!autodocs"],
  decorators: applicationMeta.decorators,
  parameters: {
    ...applicationMeta.parameters,
    appPath: "/development/automations",
  },
  argTypes: applicationMeta.argTypes,
  loaders: applicationMeta.loaders,
  beforeEach: ({ msw, loaded }) => {
    msw.use(...createApplicationHandlers(), ...automationHandlers());
    return () => loaded.router.dispose();
  },
  render: (_args, { loaded }) => <App router={loaded.router} />,
} satisfies Meta<typeof App>;
export default meta;

export const Library: ApplicationStory = {
  play: async ({ canvas }) => {
    await expect(
      await canvas.findByRole("link", { name: "Open Hallway light at dusk" })
    ).toHaveAttribute("href", `/development/automations/${automationId}`);
    await expect(
      canvas.getByRole("link", { name: "Open Settle the hallway" })
    ).toBeVisible();
    await expect(await canvas.findByText("Household")).toBeVisible();
  },
};

export const OpenInAutomations: ApplicationStory = {
  parameters: { appPath: `/development/automations/${automationId}` },
  beforeEach: ({ msw }) => {
    msw.use(
      http.get(`/v1/automations/${automationId}/history`, () =>
        HttpResponse.json({ items: [], next_cursor: null })
      )
    );
  },
  play: async ({ canvas, userEvent }) => {
    await canvas.findByRole("heading", {
      level: 1,
      name: "Hallway light at dusk",
    });
    await expect(canvas.queryByRole("switch", { name: "Enabled" })).toBeNull();
    await userEvent.click(
      canvas.getByRole("link", { name: "Open in Automations" })
    );
    await expect(
      await canvas.findByRole("button", { name: "Edit" })
    ).toBeVisible();
  },
};

export const NewDraft: ApplicationStory = {
  play: async ({ canvas, canvasElement, userEvent }) => {
    const body = within(canvasElement.ownerDocument.body);
    await canvas.findByRole("link", { name: "Open Hallway light at dusk" });
    await userEvent.click(canvas.getByRole("link", { name: "New Automation" }));
    await canvas.findByRole("heading", { level: 1, name: "New Automation" });
    // A new draft opens in the flow's edit mode: add a Message after its Wait.
    const pluses = await canvas.findAllByRole("button", {
      name: "Add a Step here",
    });
    await userEvent.click(pluses.at(-1) ?? pluses[0]);
    await userEvent.click(
      await body.findByRole("menuitem", { name: /^Message/u })
    );
    await expect(
      await canvas.findByRole("article", { name: /^Message:/u })
    ).toBeInTheDocument();
    const destination = await canvas.findByRole("combobox", {
      name: "Send to",
    });
    await userEvent.click(destination);
    await expect(
      await body.findByRole("option", { name: "Household" })
    ).toBeVisible();
    await userEvent.keyboard("{Escape}");
    await expect(destination).toHaveTextContent("Household");
    await expect(canvas.getByRole("button", { name: "Save" })).toBeVisible();
  },
};

export const Phone: ApplicationStory = {
  globals: { viewport: { value: "phone", isRotated: false } },
  play: async ({ canvas, canvasElement }) => {
    await expect(
      await canvas.findByRole("link", { name: "Open Hallway light at dusk" })
    ).toBeVisible();
    await canvas.findByText("Household");
    await expectNoHorizontalOverflow(canvasElement);
  },
};
