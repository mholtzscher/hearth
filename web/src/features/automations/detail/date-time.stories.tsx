import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect } from "storybook/test";

import { ConditionEvaluationView } from "./execution-evidence";

const meta = {
  title: "Components/Automations/Date and time evidence",
  component: ConditionEvaluationView,
  tags: ["ai-generated"],
} satisfies Meta<typeof ConditionEvaluationView>;
export default meta;
type Story = StoryObj<typeof meta>;

export const RepeatedMinute: Story = {
  args: {
    evaluation: {
      evaluated_at: "2026-11-01T06:30:00Z",
      result: "false",
      nodes: [
        {
          id: "evening",
          kind: "date_time",
          local_time: "2026-11-01T01:30",
          timezone: "America/New_York",
          offset_seconds: -18_000,
          result: "false",
        },
      ],
    },
  },
  play: async ({ canvas }) => {
    await expect(
      canvas.getByText(
        "evening: false · 2026-11-01 01:30 America/New_York (UTC-05:00, -18000 s)"
      )
    ).toBeVisible();
  },
};

export const BeforeClockChange: Story = {
  args: {
    evaluation: {
      evaluated_at: "2026-11-01T05:30:00Z",
      result: "true",
      nodes: [
        {
          id: "overnight",
          kind: "date_time",
          local_time: "2026-11-01T01:30",
          timezone: "America/New_York",
          offset_seconds: -14_400,
          result: "true",
        },
      ],
    },
  },
  play: async ({ canvas }) => {
    await expect(
      canvas.getByText(
        "overnight: true · 2026-11-01 01:30 America/New_York (UTC-04:00, -14400 s)"
      )
    ).toBeVisible();
  },
};
