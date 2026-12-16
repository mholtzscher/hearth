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
const suggestWait = ({ msw }: ApplicationContext, release?: Promise<void>) => {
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
        await release;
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

export const RetryAfterRepair: ApplicationStory = {
  play: async (context) => {
    const { canvas, canvasElement, userEvent } = context;
    const release = Promise.withResolvers<undefined>();
    const sent = suggestWait(context, release.promise);
    await userEvent.type(await openChat(context), "Shorten this wait{Enter}");
    await waitFor(() => expect(sent()).toBeDefined());
    await placed(canvasElement);
    const body = within(canvasElement.ownerDocument.body);
    const card = node(canvasElement, "settle");
    await userEvent.click(card);
    await userEvent.keyboard("{Enter}");
    await userEvent.click(await body.findByText("Edit as JSON"));
    const source = await body.findByRole("textbox", { name: "Edit as JSON" });
    await userEvent.clear(source);
    await userEvent.type(source, "unfinished");
    release.resolve(undefined);
    await canvas.findByText(/Couldn’t apply: Fix the unfinished field/u);
    await expect(source).toHaveValue("unfinished");
    await userEvent.click(body.getByRole("button", { name: "Reset" }));
    if (body.queryByRole("dialog")) {
      await userEvent.keyboard("{Escape}");
    }
    await userEvent.click(
      await canvas.findByRole("button", { name: "Apply to draft" })
    );
    await canvas.findByText("Applied to the draft");
    await expect(
      await canvas.findByRole("article", { name: /^Wait: 5 minutes/u })
    ).toBeVisible();
  },
};

export const CancelDuringTurn: ApplicationStory = {
  play: async (context) => {
    const { canvas, userEvent } = context;
    const release = Promise.withResolvers<undefined>();
    const sent = suggestWait(context, release.promise);
    await userEvent.type(await openChat(context), "Shorten this wait{Enter}");
    await waitFor(() => expect(sent()).toBeDefined());
    await userEvent.click(canvas.getByRole("button", { name: "Cancel" }));
    await canvas.findByRole("button", { name: "Edit" });
    release.resolve(undefined);
    await canvas.findByText("Not applied");
    await expect(canvas.getByRole("button", { name: "Edit" })).toBeVisible();
    await userEvent.click(
      await canvas.findByRole("button", { name: "Apply to draft" })
    );
    await waitFor(() =>
      expect(canvas.getByText("Applied to the draft")).toBeVisible()
    );
    await expect(
      await canvas.findByRole("article", { name: /^Wait: 5 minutes/u })
    ).toBeVisible();
    await expect(
      canvas.queryByRole("button", { name: "Apply to draft" })
    ).toBeNull();
  },
};

export const ApplyFromConversation: ApplicationStory = {
  parameters: { appPath: conversationPath },
  play: async (context) => {
    const { canvas, userEvent, loaded } = context;
    const sent = suggestWait(context);
    const prompt = await canvas.findByRole("textbox", { name: "Ask Hearth" });
    await waitFor(() => expect(prompt).toBeEnabled());
    await userEvent.type(prompt, "Shorten this wait{Enter}");
    await canvas.findByText("I shortened the wait.");
    await waitFor(() => expect(prompt).not.toHaveAttribute("readonly"));
    await expect(sent()).not.toHaveProperty("automation_context");
    await expect(canvas.queryByText("Applied to the draft")).toBeNull();
    await userEvent.click(
      await canvas.findByRole("button", { name: "Review and save" })
    );
    await waitFor(() =>
      expect(loaded.router.state.location.pathname).toBe(path)
    );
    await expect(
      await canvas.findByRole("button", { name: "Undo" })
    ).toBeVisible();
    await expect(canvas.getByRole("button", { name: "Save" })).toBeEnabled();
  },
};

export const DraftAwayFromEditor: ApplicationStory = {
  play: async (context) => {
    const { canvas, canvasElement, userEvent, loaded } = context;
    const sent = suggestWait(context);
    await userEvent.click(await canvas.findByRole("button", { name: "Edit" }));
    await placed(canvasElement);
    const card = node(canvasElement, "settle");
    await userEvent.click(card);
    const duration = await within(card).findByLabelText("Duration");
    await userEvent.clear(duration);
    await userEvent.type(duration, "7{Enter}");
    await canvas.findByText("Editing · unsaved changes");
    await userEvent.click(canvas.getByRole("link", { name: "Home" }));
    const prompt = await canvas.findByRole("textbox", { name: "Ask Hearth" });
    await waitFor(() => expect(prompt).toBeEnabled());
    await userEvent.type(prompt, "Shorten this wait{Enter}");
    await canvas.findByText("I shortened the wait.");
    await expect(sent()).not.toHaveProperty("automation_context");
    await expect(
      canvas.queryByRole("group", { name: "Selected Automation" })
    ).toBeNull();
    const source = loaded.router.state.location.pathname;
    await expect(source).toMatch(/^\/conversations\//u);
    await userEvent.click(
      await canvas.findByRole("button", { name: "Review and save" })
    );
    await waitFor(() =>
      expect(loaded.router.state.location.pathname).toBe(path)
    );
    await expect(
      await canvas.findByRole("link", { name: "Open conversation full-page" })
    ).toHaveAttribute("href", source);
    await expect(
      await canvas.findByText("I shortened the wait.")
    ).toBeVisible();
    await expect(
      await canvas.findByRole("article", { name: /^Wait: 5 minutes/u })
    ).toBeVisible();
    await userEvent.click(await canvas.findByRole("button", { name: "Undo" }));
    await expect(
      await canvas.findByRole("article", { name: /^Wait: 7 minutes/u })
    ).toBeVisible();
    await userEvent.click(
      canvas.getByRole("button", {
        name: "New conversation about this Automation",
      })
    );
    await expect(loaded.router.state.location.search).toBe("");
    await expect(
      canvas.queryByRole("link", { name: "Open conversation full-page" })
    ).toBeNull();
  },
};

export const ApplyFromView: ApplicationStory = {
  play: async (context) => {
    const { canvas, userEvent, loaded } = context;
    const sent = suggestWait(context);
    await userEvent.type(await openChat(context), "Shorten this wait{Enter}");
    await waitFor(() =>
      expect(canvas.getByText("Applied to the draft")).toBeVisible()
    );
    await expect(
      await canvas.findByText("Editing · unsaved changes")
    ).toBeVisible();
    await expect(
      canvas.queryByRole("button", { name: "Review and save" })
    ).toBeNull();
    await userEvent.click(canvas.getByRole("button", { name: "Close Hearth" }));
    await openChat(context);
    await waitFor(() =>
      expect(canvas.getByText("Applied to the draft")).toBeVisible()
    );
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
    await canvas.findByText("Applied to the draft");
    await expect(
      canvas.queryByRole("button", { name: "Review and save" })
    ).toBeNull();
    await userEvent.click(await body.findByRole("radio", { name: "Editor" }));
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
    const afterSave = canvas.getByRole("switch", {
      name: "Turn on after saving",
    });
    await expect(afterSave).not.toBeChecked();
    afterSave.focus();
    await userEvent.keyboard(" ");
    await expect(afterSave).toBeChecked();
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
      canvas.getByRole("switch", { name: "Automatic Runs" })
    ).toBeChecked();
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
