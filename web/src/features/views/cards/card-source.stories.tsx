import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, waitFor, within } from "storybook/test";

import {
  deviceId,
  entityId,
  fixtureNow,
  observedAt,
} from "../../../../.storybook/fixtures";
import { expectNoHorizontalOverflow } from "../../../../.storybook/play";
import { CardSource } from "./card-source";

const meta = {
  title: "Components/Cards/CardSource",
  component: CardSource,
  tags: ["ai-generated"],
  args: {
    title: "Living room",
    observedAt,
    observedLabel: "Observed",
    now: Date.parse(fixtureNow),
    sources: [
      {
        entityId: entityId(15),
        label: "Living room",
        availability: "available",
        enabled: true,
        deviceId: deviceId(2),
      },
    ],
  },
  parameters: {
    docs: {
      description: {
        component:
          "A card's Source details: an anchored popover at a desk and a focus-contained sheet on a phone. Each source links to its Entity.",
      },
    },
  },
} satisfies Meta<typeof CardSource>;
export default meta;
type Story = StoryObj<typeof meta>;

type StoryContext = Parameters<NonNullable<Story["play"]>>[0];

const openSource = async (
  { canvas, userEvent }: StoryContext,
  name = "Reading details"
) => {
  const trigger = canvas.getByRole("button", { name: "Source" });
  await userEvent.click(trigger);
  const panel = await canvas.findByRole("dialog", { name });
  // The SDK puts the sheet's viewport in the top layer around the dialog.
  await expect(panel.closest(":popover-open")).toBeInTheDocument();
  await expect(panel).toBeVisible();
  const details = within(panel);
  await expect(details.getByRole("heading", { name })).toBeVisible();
  return { trigger, panel, details };
};

export const SingleSource: Story = {
  play: async (context) => {
    const { details, panel } = await openSource(context);
    await expect(panel).toHaveAttribute("data-presentation", "popover");
    await expect(panel).not.toHaveAttribute("aria-modal", "true");
    await expect(
      details.getByRole("link", { name: "Living room" })
    ).toHaveAttribute("href", `/entities/${entityId(15)}`);
    await expect(details.getByText("Available")).toBeVisible();
    await expect(
      await details.findByRole("link", { name: "Hallway lamp" })
    ).toHaveAttribute("href", `/devices/${deviceId(2)}`);
    await expect(details.getByText(deviceId(2))).toBeVisible();
  },
};

/** An Entity without a Device shows no Device row. */
export const WithoutDevice: Story = {
  args: {
    sources: [
      {
        entityId: entityId(15),
        label: "Living room",
        availability: "available",
        enabled: true,
      },
    ],
  },
  play: async (context) => {
    const { details } = await openSource(context);
    await expect(details.queryByText("Device")).not.toBeInTheDocument();
    await expect(
      details.queryByRole("link", { name: /Hallway lamp|Device details/u })
    ).not.toBeInTheDocument();
  },
};
/** Each source of a multi-reading card states its own availability and enablement. */
export const SeveralSources: Story = {
  args: {
    title: "Rooms",
    observedLabel: "Oldest reading",
    sources: [
      {
        entityId: entityId(15),
        label: "Living room",
        availability: "available",
        enabled: true,
        deviceId: deviceId(2),
      },
      {
        entityId: entityId(114),
        label: "Bedroom temperature",
        availability: "unavailable",
        enabled: false,
        deviceId: deviceId(3),
      },
    ],
  },
  play: async (context) => {
    const { details } = await openSource(context);
    await expect(
      await details.findByRole("heading", { name: "Sources" })
    ).toBeVisible();
    await expect(details.getByText("Unavailable")).toBeVisible();
    await expect(details.getByText("Disabled")).toBeVisible();
    await expect(
      await details.findByRole("link", { name: "Hallway lamp" })
    ).toBeVisible();
    await expect(
      await details.findByRole("link", { name: "Weather station" })
    ).toBeVisible();
  },
};

export const NeverObserved: Story = {
  args: { observedAt: undefined },
  play: async (context) => {
    const { details } = await openSource(context, "Source details");
    await expect(details.queryByText("Observed at")).not.toBeInTheDocument();
    await expect(
      details.queryByText("Observation age")
    ).not.toBeInTheDocument();
  },
};

export const PhoneSheet: Story = {
  globals: { viewport: { value: "phone", isRotated: false } },
  play: async (context) => {
    const { canvasElement } = context;
    const { panel, details } = await openSource(context);
    await expect(panel).toHaveAttribute("data-presentation", "sheet");
    await expect(panel).toHaveAttribute("aria-modal", "true");
    await expect(
      await details.findByRole("link", { name: "Hallway lamp" })
    ).toBeVisible();
    const view = canvasElement.ownerDocument.defaultView;
    if (!view) {
      throw new Error("The story canvas has no window");
    }
    await waitFor(() =>
      expect(panel.getBoundingClientRect().bottom).toBeCloseTo(
        view.innerHeight,
        0
      )
    );
    await expectNoHorizontalOverflow(canvasElement);
  },
};

const dismissSource = async (context: StoryContext) => {
  const { trigger, panel, details } = await openSource(context);
  await context.userEvent.click(
    details.getByRole("button", { name: "Close details" })
  );
  await waitFor(() => expect(panel).not.toBeInTheDocument());
  await waitFor(() => expect(trigger).toHaveFocus());

  const reopened = await openSource(context);
  await context.userEvent.keyboard("{Escape}");
  await waitFor(() => expect(reopened.panel).not.toBeInTheDocument());
  await waitFor(() => expect(trigger).toHaveFocus());
};

export const DesktopDismissal: Story = {
  play: dismissSource,
};

export const PhoneDismissal: Story = {
  globals: { viewport: { value: "phone", isRotated: false } },
  play: async (context) => {
    await dismissSource(context);
    await expectNoHorizontalOverflow(context.canvasElement);
  },
};
