import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect } from "storybook/test";

import { parseAutomationResponse } from "../../../api/automation-json";
import type {
  AutomationSequenceTrigger,
  AutomationSkip,
} from "../../../api/types";
import { AutomationSkipView } from "./skip-view";
import { AutomationTriggerList } from "./trigger-description";

const triggers: AutomationSequenceTrigger[] = [
  {
    kind: "sequence",
    id: "arrival",
    within_seconds: 300,
    stages: [
      {
        entity_id: "ent_door",
        comparisons: [
          { value_pointer: "/value", operator: "eq", operand: true },
        ],
        for_seconds: 5,
      },
      {
        entity_id: "ent_motion",
        comparisons: [
          { value_pointer: "/value", operator: "eq", operand: true },
        ],
        for_seconds: 10,
      },
    ],
  },
];
const labels = new Map([
  ["ent_door", "Front door"],
  ["ent_motion", "Hall motion"],
]);
const deadline = "2026-11-08T22:35:05Z";
const due = "2026-11-08T22:30:25Z";
const skip: AutomationSkip = {
  id: "ask_arrival",
  automation_id: "aut_arrival",
  automation_name: "Welcome home",
  revision: 3,
  reason: "automation_busy",
  skipped_at: due,
  condition_decision: { mode: "not_configured", bypass_requested: false },
  matched_triggers: triggers,
  cause: {
    kind: "sequence",
    evidence: {
      trigger_id: triggers[0].id,
      deadline,
      stages: [
        {
          started_at: "2026-11-08T22:30:00Z",
          due_at: "2026-11-08T22:30:05Z",
          confirmed_at: "2026-11-08T22:30:05Z",
        },
        {
          started_at: "2026-11-08T22:30:15Z",
          due_at: due,
          confirmed_at: due,
        },
      ],
    },
  },
};

const meta = {
  title: "Components/Automations/Sequence status",
  component: AutomationTriggerList,
  tags: ["ai-generated"],
  args: { triggers, labels },
  render: (args) => <AutomationTriggerList {...args} labels={labels} />,
} satisfies Meta<typeof AutomationTriggerList>;
export default meta;
type Story = StoryObj<typeof meta>;

export const SingleStage: Story = {
  args: {
    triggers: [
      {
        kind: "sequence",
        id: "door",
        stages: [
          {
            entity_id: "ent_door",
            comparisons: [
              { value_pointer: "/value", operator: "eq", operand: true },
            ],
            for_seconds: 1,
          },
        ],
      },
    ],
    statuses: [{ trigger_id: "door", stage: 1 }],
  },
  play: async ({ canvas }) => {
    await expect(canvas.getByText("1 second")).toBeVisible();
    await expect(canvas.getByText("Waiting for a report")).toBeVisible();
    await expect(
      canvas.queryByText(/Stage 1|Deadline|Finish within/u)
    ).toBeNull();
  },
};

export const Rearming: Story = {
  args: {
    statuses: [{ trigger_id: "arrival", stage: 1, rearming: true }],
  },
  play: async ({ canvas }) => {
    const message = canvas.getByText(/Waiting for the final condition/u);
    await expect(message.closest("li")).toHaveTextContent("Hall motion");
    await expect(
      canvas.queryByText(/Waiting for a report|Timing|Deadline/u)
    ).toBeNull();
    await expect(canvas.queryByText("Stage 1 of 2")).toBeNull();
  },
};

export const Waiting: Story = {
  args: {
    statuses: [
      { trigger_id: "arrival", stage: 2, deadline: "2026-11-08T22:35:05Z" },
    ],
  },
  play: async ({ canvas }) => {
    await expect(canvas.getByText("Waiting for a report")).toBeVisible();
    await expect(canvas.queryByText(/Timing/u)).toBeNull();
  },
};

export const Timing: Story = {
  args: {
    statuses: [
      {
        trigger_id: "arrival",
        stage: 2,
        due_at: "2026-11-08T22:30:25Z",
        deadline: "2026-11-08T22:35:05Z",
      },
    ],
  },
  play: async ({ canvas }) => {
    await expect(canvas.getByText("Stage 2 of 2")).toBeVisible();
    await expect(canvas.getByText(/Timing/u)).toHaveTextContent(
      new Date(due).toLocaleString()
    );
    await expect(canvas.getByText("Deadline")).toHaveTextContent(
      new Date(deadline).toLocaleString()
    );
  },
};

export const AfterExpiry: Story = {
  args: { statuses: [{ trigger_id: "arrival", stage: 1 }] },
  play: async ({ canvas }) => {
    await expect(canvas.getByText("Stage 1 of 2")).toBeVisible();
    await expect(canvas.queryByText(/Deadline/u)).toBeNull();
  },
};

export const Disabled: Story = {
  play: async ({ canvas }) => {
    await expect(canvas.getByText("Stage 2")).toBeVisible();
    await expect(canvas.queryByText(/Waiting for a report/u)).toBeNull();
  },
};

export const Skipped: Story = {
  render: () => (
    <AutomationSkipView
      labels={labels}
      skip={parseAutomationResponse<AutomationSkip>(JSON.stringify(skip))}
    />
  ),
  play: async ({ canvas }) => {
    await expect(canvas.getByText("Stage 1 confirmed")).toBeVisible();
    await expect(canvas.getByText("Stage 2 confirmed")).toBeVisible();
    await expect(canvas.queryByText(/Waiting for a report/u)).toBeNull();
  },
};
