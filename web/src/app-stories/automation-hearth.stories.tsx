import type { Meta } from "@storybook/react-vite";
import { http, HttpResponse } from "msw";
import { expect, waitFor, within } from "storybook/test";

import { applicationMeta } from "../../.storybook/application";
import type {
  ApplicationStory,
  ApplicationContext,
} from "../../.storybook/application";
import {
  createApplicationHandlers,
  conversationId,
  conversationPath,
  sentReply,
} from "../../.storybook/application-fixtures";
import {
  automationGraphHandlers,
  graphHousehold,
  hallwayDocument,
} from "../../.storybook/automation-graph-fixtures";
import { fixtureNow } from "../../.storybook/fixtures";
import {
  hallwayAutomationId,
  householdAutomationHandlers,
} from "../../.storybook/household-automation-fixtures";
import { expectNoHorizontalOverflow } from "../../.storybook/play";
import type { AutomationChanges } from "../api/agent";
import App from "../app";
import { node, placed } from "../features/automations/flow/flow-story-helpers";

const path = `/automations/${hallwayAutomationId}`;
const meta = {
  title: "Application/Automations/Hearth",
  component: App,
  tags: ["ai-generated", "!autodocs"],
  decorators: applicationMeta.decorators,
  parameters: {
    ...applicationMeta.parameters,
    ...graphHousehold,
    appPath: path,
  },
  argTypes: applicationMeta.argTypes,
  loaders: applicationMeta.loaders,
  beforeEach: ({ msw, loaded }) => {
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

const openChat = async ({ canvas, userEvent }: ApplicationContext) => {
  await userEvent.click(
    await canvas.findByRole("button", { name: "Ask Hearth" })
  );
  const field = await canvas.findByRole("textbox", { name: "Ask Hearth" });
  await waitFor(() => expect(field).toHaveFocus());
  await expect(
    canvas.getByRole("heading", { name: "Hearth", level: 2 })
  ).toBeVisible();
  await expect(field).toHaveAttribute(
    "placeholder",
    "Ask Hearth to change this Automation…"
  );
  return field;
};
const expectCentered = (canvasElement: HTMLElement) =>
  waitFor(() => {
    const canvas = canvasElement.querySelector(
      '[data-slot="automation-flow-canvas"]'
    );
    if (!canvas) {
      throw new Error("Missing flow canvas");
    }
    const frame = canvas.getBoundingClientRect();
    const cards = Array.from(
      canvas.querySelectorAll(".react-flow__node"),
      (card) => card.getBoundingClientRect()
    );
    const left = Math.min(...cards.map((card) => card.left));
    const right = Math.max(...cards.map((card) => card.right));
    expect(right).toBeGreaterThan(left);
    expect(left - frame.left).toBeCloseTo(frame.right - right, 0);
    return frame.width;
  });

export const RecentConversation: ApplicationStory = {
  beforeEach: ({ msw }) => {
    const row = {
      created_at: fixtureNow,
      message_count: 2,
      preview: "Shorten the wait",
      automation: {
        automation_id: hallwayAutomationId,
        name: "Old hallway name",
      },
    };
    msw.use(
      http.get("/v1/agent/conversations", () =>
        HttpResponse.json({
          conversations: [
            {
              ...row,
              id: "other",
              preview: "Different draft",
              automation: { name: "Hallway light at dusk" },
            },
            { ...row, id: conversationId },
            { ...row, id: "older", preview: "Previous discussion" },
          ],
        })
      )
    );
  },
  play: async (context) => {
    const { canvas, canvasElement, loaded, userEvent } = context;
    const width = await expectCentered(canvasElement);
    await openChat(context);
    await expect(await expectCentered(canvasElement)).toBeLessThan(width);
    await expect(
      canvas.getByRole("link", { name: "Open conversation full-page" })
    ).toHaveAttribute("href", conversationPath);
    const row = await canvas.findByRole("link", {
      name: "Shorten the wait Hallway light at dusk",
    });
    await expect(row).toHaveAttribute("href", conversationPath);
    await expect(canvas.getByRole("button", { name: "Edit" })).toBeVisible();
    await expect(loaded.router.state.location.pathname).toBe(path);
    await userEvent.click(canvas.getByRole("button", { name: "Close Hearth" }));
    await expect(await expectCentered(canvasElement)).toBe(width);
  },
};
export const EditWithHearth: ApplicationStory = {
  play: async (context) => {
    const { canvas, userEvent } = context;
    await userEvent.click(await canvas.findByRole("button", { name: "Edit" }));
    await openChat(context);
    await expect(
      await canvas.findByRole("button", { name: "Save" })
    ).toBeDisabled();
  },
};

const proposal: AutomationChanges = {
  kind: "hearth.automation_changes",
  schema_version: 1,
  artifact_id: "aart_019a5b00-0000-7000-8000-000000000002",
  summary: "Shorten the hallway wait to five minutes.",
  base: {
    mode: "replace",
    automation_id: hallwayAutomationId,
    expected_revision: 3,
    definition_sha256: "0".repeat(64),
  },
  changes: [
    {
      op: "set",
      target: "step:settle",
      pointer: "/duration_ms",
      value: 300_000,
    },
  ],
  definition_json: hallwayDocument.source.replace("600000", "300000"),
};
const suggestWait = ({ msw }: ApplicationContext) => {
  let sent: unknown;
  const call = "wait";
  const event = {
    type: "automation.presented",
    call_id: call,
    artifact: proposal,
  };
  msw.use(
    http.post(
      "/v1/agent/conversations/:id/messages/stream",
      async ({ request }) => {
        sent = await request.json();
        return new HttpResponse(
          [event, { type: "turn.finished", reply: "I shortened the wait." }]
            .map((item) => `data: ${JSON.stringify(item)}\n\n`)
            .join(""),
          { headers: { "Content-Type": "text/event-stream" } }
        );
      }
    ),
    http.get("/v1/agent/conversations/:id/messages", () =>
      HttpResponse.json({
        messages: sent
          ? [
              { role: "user", content: "Shorten this wait" },
              {
                role: "assistant",
                content: "",
                tool_calls: ["propose_automation_changes"],
              },
              { role: "tool", content: "{}", artifacts: [proposal] },
              { role: "assistant", content: "I shortened the wait." },
            ].map((row, index) => ({
              ...row,
              message_id: index + 1,
              created_at: fixtureNow,
            }))
          : [],
      })
    )
  );
  return () => sent;
};

export const ApplyFromView: ApplicationStory = {
  play: async (context) => {
    const { canvas, userEvent, loaded } = context;
    const sent = suggestWait(context);
    await userEvent.type(await openChat(context), "Shorten this wait{Enter}");
    await waitFor(() =>
      expect(canvas.getByText("Applied to the draft")).toBeVisible()
    );
    await expect(canvas.getByText("Editing · unsaved changes")).toBeVisible();
    await expect(sent()).toMatchObject({
      automation_context: {
        mode: "replace",
        automation_id: hallwayAutomationId,
        expected_revision: 3,
        definition_json: expect.stringContaining("settle"),
      },
    });
    await expect(loaded.router.state.location.pathname).toBe(path);
    await expect(canvas.getByRole("button", { name: "Save" })).toBeEnabled();
    await expect(
      await canvas.findByRole("button", { name: "Undo" })
    ).toBeEnabled();
  },
};
export const AskFromStep: ApplicationStory = {
  play: async (context) => {
    const { canvas, canvasElement, userEvent } = context;
    const sent = suggestWait(context);
    await userEvent.click(await canvas.findByRole("button", { name: "Edit" }));
    await placed(canvasElement);
    await userEvent.click(node(canvasElement, "lamp-on"));
    const field = await within(canvasElement.ownerDocument.body).findByRole(
      "textbox",
      { name: "Ask Hearth about this" }
    );
    await userEvent.type(field, "Shorten this wait{Enter}");
    await waitFor(() =>
      expect(canvas.getByText("Applied to the draft")).toBeVisible()
    );
    await expect(sent()).toMatchObject({
      text: "Shorten this wait",
      automation_context: {
        automation_id: hallwayAutomationId,
        focus: ["step:lamp-on"],
      },
    });
  },
};
export const PhoneChat: ApplicationStory = {
  globals: { viewport: { value: "phone", isRotated: false } },
  beforeEach: ({ msw }) => {
    msw.use(
      http.get("/v1/agent/conversations", () =>
        HttpResponse.json({
          conversations: [
            {
              id: conversationId,
              created_at: fixtureNow,
              preview: "Check room 1.",
              message_count: 30,
              automation: {
                automation_id: hallwayAutomationId,
                name: "Hallway light at dusk",
              },
            },
          ],
        })
      ),
      ...createApplicationHandlers({ messages: "long" })
    );
  },
  play: async ({ canvas, canvasElement, userEvent }) => {
    await canvas.findByRole("button", { name: "Edit" });
    const body = within(canvasElement.ownerDocument.body);
    await userEvent.click(await body.findByRole("radio", { name: "Chat" }));
    await canvas.findByText("Check room 15.");
    const send = canvas.getByRole("button", { name: "Send message" });
    await expect(send).toBeVisible();
    await expect(send.getBoundingClientRect().bottom).toBeLessThanOrEqual(
      window.innerHeight
    );
    await expect(
      canvas.getByRole("heading", { level: 1 }).getBoundingClientRect().top
    ).toBeGreaterThanOrEqual(0);
    await expectNoHorizontalOverflow(canvasElement);
  },
};
export const PhoneTabs: ApplicationStory = {
  globals: { viewport: { value: "phone", isRotated: false } },
  play: async (context) => {
    const { canvas, canvasElement, userEvent } = context;
    suggestWait(context);
    await canvas.findByRole("button", { name: "Edit" });
    const body = within(canvasElement.ownerDocument.body);
    await userEvent.click(await body.findByRole("radio", { name: "Chat" }));
    await userEvent.type(
      await canvas.findByRole("textbox", { name: "Ask Hearth" }),
      "Shorten this wait{Enter}"
    );
    await userEvent.click(
      await canvas.findByRole("button", { name: "Open in canvas" })
    );
    await expect(
      await body.findByRole("radio", { name: "Editor", checked: true })
    ).toBeVisible();
    await expect(
      await canvas.findByRole("button", { name: "Undo" })
    ).toBeVisible();
    await expectCentered(canvasElement);
    await expectNoHorizontalOverflow(canvasElement);
  },
};
export const NewAutomation: ApplicationStory = {
  parameters: { appPath: "/automations" },
  play: async ({ canvas, loaded, userEvent }) => {
    await userEvent.click(
      await canvas.findByRole("button", { name: "New Automation" })
    );
    await canvas.findByRole("heading", { name: "New Automation", level: 1 });
    await expect(loaded.router.state.location.pathname).toBe(
      "/automations/new"
    );
    await userEvent.click(canvas.getByRole("button", { name: "Ask Hearth" }));
    await expect(
      await canvas.findByRole("textbox", { name: "Ask Hearth" })
    ).toHaveAttribute("placeholder", "Describe the Automation you want…");
    await userEvent.type(
      canvas.getByRole("textbox", { name: "Ask Hearth" }),
      "Check the living room{Enter}"
    );
    await canvas.findByText(sentReply);
    const href = canvas
      .getByRole("link", { name: "Open conversation full-page" })
      .getAttribute("href");
    await userEvent.click(canvas.getByRole("button", { name: "Save" }));
    await waitFor(() =>
      expect(loaded.router.state.location.pathname).toMatch(
        /^\/automations\/aut_01950000-/u
      )
    );
    await canvas.findByRole("button", { name: "Edit" });
    await expect(
      await canvas.findByRole("link", { name: "Open conversation full-page" })
    ).toHaveAttribute("href", href);
    await expect(
      await canvas.findByRole("link", {
        name: "Check the living room New Automation",
      })
    ).toHaveAttribute("href", href);
    await expect(
      await canvas.findByRole("heading", { name: "New Automation", level: 1 })
    ).toBeVisible();
  },
};
export const SaveProblem: ApplicationStory = {
  parameters: { appPath: "/automations/new" },
  beforeEach: ({ msw }) => {
    msw.use(
      http.post("/v1/automations", () =>
        HttpResponse.json(
          {
            detail: "Check the Wait.",
            diagnostics: [
              {
                step_id: "wait",
                path: "/steps/0/duration_ms",
                code: "invalid_duration",
              },
            ],
          },
          { status: 422 }
        )
      )
    );
  },
  play: async ({ canvas, userEvent, canvasElement }) => {
    await canvas.findByRole("heading", { name: "New Automation", level: 1 });
    await placed(canvasElement);
    await userEvent.click(canvas.getByRole("button", { name: "Save" }));
    await userEvent.click(
      await canvas.findByRole("button", { name: "Show Step wait" })
    );
    await waitFor(() =>
      expect(
        node(canvasElement, "wait").closest(".react-flow__node")
      ).toHaveFocus()
    );
    await expect(
      canvas.getByRole("button", { name: "Save as new" })
    ).toBeVisible();
  },
};
