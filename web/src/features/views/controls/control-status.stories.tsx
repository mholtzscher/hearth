import type { Meta, StoryObj } from "@storybook/react-vite";
import type { ComponentProps } from "react";
import { expect, waitFor } from "storybook/test";

import { withPendingCommand } from "../../../../.storybook/command-gate";
import { entityId, fixtureEntity } from "../../../../.storybook/fixtures";
import { useObservedEntity } from "../../../../.storybook/use-observed-entity";
import { ControlStatus } from "./control-status";
import { PowerSwitch } from "./power-switch";

const WithSwitch = (args: ComponentProps<typeof ControlStatus>) => {
  const entity = useObservedEntity(fixtureEntity(4));
  if (!entity) {
    return null;
  }
  return (
    <>
      <PowerSwitch entity={entity} label="Office plug power" />
      <ControlStatus {...args} />
    </>
  );
};

const meta = {
  title: "Components/Controls/ControlStatus",
  component: ControlStatus,
  tags: ["ai-generated"],
  args: {
    entityId: entityId(4),
    subject: "power",
    idle: "Since 3:20 AM",
    pending: (requested) =>
      requested === true ? "Turning on…" : "Turning off…",
  },
  // The status line reads the Command queue, so each story pairs it with the switch that sends the Command.
  render: (args) => <WithSwitch {...args} />,
  parameters: {
    docs: {
      description: {
        component:
          "The reserved line under a control. Pending text is a polite status and a failure is an alert that stays until the next request.",
      },
    },
  },
} satisfies Meta<typeof ControlStatus>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Idle: Story = {
  play: async ({ canvas }) => {
    await expect(canvas.getByRole("status")).toHaveTextContent("Since 3:20 AM");
  },
};

// Snapshot the handoff at insertion: a later assertion can miss the entire fade.
const readExit = (root: HTMLElement, status: HTMLElement) => {
  const leaving = root.querySelector('[data-slot="pending-status-exit"]');
  if (!leaving) {
    return;
  }
  return {
    hidden: leaving.getAttribute("aria-hidden"),
    words: getComputedStyle(leaving, "::before").content,
    animation: getComputedStyle(leaving).animationName,
    statusOpacity: getComputedStyle(status).opacity,
  };
};

export const MotionPending: Story = {
  name: "Motion · Pending dot",
  tags: ["motion"],
  play: async ({ args, canvas, canvasElement, msw, userEvent }) => {
    const control = canvas.getByRole("switch");
    const status = canvas.getByRole("status");
    let exit: ReturnType<typeof readExit>;
    const observer = new MutationObserver(() => {
      exit ??= readExit(canvasElement, status);
    });
    observer.observe(canvasElement, { childList: true, subtree: true });
    try {
      await withPendingCommand(
        msw,
        args.entityId,
        { operation: "set", parameters: { value: true } },
        {
          pending: async () => {
            await userEvent.click(control);
            await expect(await canvas.findByText("Turning on…")).toBeVisible();
            const dot = canvasElement.querySelector(
              '[data-slot="pending-command-dot"]'
            );
            await expect(dot).toBeInTheDocument();
            await expect(dot && getComputedStyle(dot).animationName).toBe(
              matchMedia("(prefers-reduced-motion: reduce)").matches
                ? "none"
                : "view-pending"
            );
          },
          settled: async () => {
            await waitFor(() =>
              expect(control).not.toHaveAttribute("aria-busy")
            );
            await expect(control).toHaveAttribute("aria-checked", "true");
            await expect(
              canvasElement.querySelector('[data-slot="pending-command-dot"]')
            ).toBeNull();
            await expect(status).toHaveTextContent("Since 3:20 AM");
            // Reduced motion keeps opacity fades, including this handoff.
            await expect(exit).toStrictEqual({
              hidden: "true",
              words: '"Turning on…"',
              animation: "motion-fade-out",
              statusOpacity: "0",
            });
            await waitFor(() =>
              expect(
                canvasElement.querySelector('[data-slot="pending-status-exit"]')
              ).toBeNull()
            );
            await expect(status).toBeVisible();
          },
        }
      );
    } finally {
      observer.disconnect();
    }
  },
};
export const Rejected: Story = {
  name: "Motion · Rejection status",
  tags: ["motion"],
  play: async ({ args, canvas, msw, userEvent }) => {
    const control = canvas.getByRole("switch");
    await withPendingCommand(
      msw,
      args.entityId,
      { operation: "set", parameters: { value: true } },
      {
        outcome: "reject",
        pending: async () => {
          await userEvent.click(control);
          await expect(await canvas.findByText("Turning on…")).toBeVisible();
        },
        settled: async () => {
          await expect(await canvas.findByRole("alert")).toHaveTextContent(
            "Change rejected. Try again."
          );
          await expect(control).toHaveAttribute("aria-checked", "false");
        },
      }
    );
  },
};
