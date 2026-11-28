import type { Meta, StoryObj } from "@storybook/react-vite";
import { useState } from "react";
import { expect, fn, userEvent } from "storybook/test";

import {
  Timeline,
  TimelineEarlierButton,
  TimelineEntry,
  TimelineGroup,
} from "./timeline";

const meta = {
  title: "Components/Timeline",
  component: TimelineEntry,
  tags: ["ai-generated"],
  decorators: [
    (Story) => (
      <div className="px-7 py-6">
        <div className="max-w-[360px]">
          <Story />
        </div>
      </div>
    ),
  ],
  args: { children: "Front door open for 6 min" },
} satisfies Meta<typeof TimelineEntry>;
export default meta;
type Story = StoryObj<typeof meta>;

const at = (time: string) => ({
  dateTime: `2026-11-09T${time}:00Z`,
  text: new Date(`2026-11-09T${time}:00Z`).toLocaleTimeString([], {
    hour: "numeric",
    minute: "2-digit",
  }),
});

/** Series dots on a rail, as the State timeline's Feed draws changes. */
export const Series: Story = {
  render: () => (
    <Timeline>
      <TimelineGroup heading="This morning">
        <TimelineEntry time={at("09:12")} color="var(--chart-1)">
          <b className="font-medium">Front door</b>{" "}
          <span className="text-muted-foreground">open for 6 min</span>
        </TimelineEntry>
        <TimelineEntry
          time={at("08:40")}
          color="var(--chart-2)"
          detail={<div className="bg-gray-2 mt-1.5 h-2.5 rounded-xs" />}
        >
          <b className="font-medium">Porch light</b>{" "}
          <span className="text-muted-foreground">on 4 times</span>
        </TimelineEntry>
      </TimelineGroup>
      <TimelineGroup heading="Overnight">
        <TimelineEntry time={at("02:05")} color="var(--chart-1)">
          <b className="font-medium">Front door</b>{" "}
          <span className="text-muted-foreground">closed</span>
        </TimelineEntry>
      </TimelineGroup>
      <TimelineEarlierButton>Show 8 earlier changes</TimelineEarlierButton>
    </Timeline>
  ),
  play: async ({ canvas, canvasElement }) => {
    await expect(
      canvas.getByRole("list", { name: "This morning" })
    ).toBeVisible();
    await expect(
      canvasElement.querySelector("time")?.getAttribute("datetime")
    ).toBe("2026-11-09T09:12:00Z");
  },
};

const onPress = fn();

const Pressable = () => {
  const [selected, setSelected] = useState<string | null>("b");
  const entry = (id: string, time: string, color: string, words: string) => (
    <TimelineEntry
      time={{ ...at(time), prefix: "Today" }}
      color={color}
      marker="status"
      rail={false}
      pending={id === "a"}
      press={{
        pressed: selected === id,
        onPress: () => {
          setSelected(selected === id ? null : id);
          onPress(id);
        },
      }}
      attributes={{ "data-entry-id": id }}
    >
      {words}
    </TimelineEntry>
  );
  return (
    <Timeline>
      <TimelineGroup heading="Today" inset>
        {entry("a", "09:58", "var(--color-info)", "Running")}
        {entry("b", "07:30", "var(--color-destructive)", "Failed")}
        {entry("c", "06:30", "var(--color-gray-7)", "Worked")}
      </TimelineGroup>
      <TimelineEarlierButton inset>Show earlier runs</TimelineEarlierButton>
    </Timeline>
  );
};

/** Status dots without a rail, each entry one press target with a selected state. */
export const PressableStatus: Story = {
  render: () => <Pressable />,
  play: async ({ canvas }) => {
    const failed = canvas.getByRole("button", { name: /Failed$/u });
    await expect(failed).toHaveAttribute("aria-pressed", "true");
    await expect(failed).toHaveAccessibleName(
      /^Today, \d+:\d{2}\s[AP]M Failed$/u
    );
    const worked = canvas.getByRole("button", { name: /Worked$/u });
    await userEvent.click(worked);
    await expect(onPress).toHaveBeenCalledWith("c");
    await expect(worked).toHaveAttribute("aria-pressed", "true");
    await expect(failed).toHaveAttribute("aria-pressed", "false");
    await expect(worked).toHaveFocus();
  },
};
