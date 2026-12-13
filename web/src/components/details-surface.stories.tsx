import type { Meta, StoryObj } from "@storybook/react-vite";
import type { ComponentProps } from "react";
import { useState } from "react";
import { Link } from "react-router-dom";
import { expect, fn, waitFor, within } from "storybook/test";

import { expectNoHorizontalOverflow } from "../../.storybook/play";
import { Button } from "./button";
import { DetailsSurface } from "./details-surface";

const ReadingDetails = (args: ComponentProps<typeof DetailsSurface>) => {
  const [open, setOpen] = useState(args.open);
  return (
    <DetailsSurface
      {...args}
      open={open}
      onOpenChange={(next) => {
        setOpen(next);
        args.onOpenChange(next);
      }}
    />
  );
};

const meta = {
  title: "Components/DetailsSurface",
  component: DetailsSurface,
  tags: ["ai-generated"],
  args: {
    open: false,
    onOpenChange: fn(),
    title: "Reading details",
    description: "Living room temperature",
    trigger: <Button variant="ghost">Source</Button>,
    children: (
      <Link className="text-link" to="/entities/temperature">
        Temperature sensor
      </Link>
    ),
  },
  render: (args) => <ReadingDetails {...args} />,
  parameters: {
    viewport: {
      options: {
        anchored: {
          name: "Anchored",
          styles: { width: "721px", height: "844px" },
        },
        sheet: { name: "Sheet", styles: { width: "720px", height: "844px" } },
      },
    },
  },
} satisfies Meta<typeof DetailsSurface>;
export default meta;
type Story = StoryObj<typeof meta>;

const openDetails = async ({
  canvas,
  userEvent,
}: Parameters<NonNullable<Story["play"]>>[0]) => {
  const trigger = canvas.getByRole("button", { name: "Source" });
  trigger.focus();
  await userEvent.keyboard("{Enter}");
  const dialog = await canvas.findByRole("dialog", { name: "Reading details" });
  await expect(dialog).toHaveAccessibleDescription("Living room temperature");
  const close = within(dialog).getByRole("button", { name: "Close details" });
  await waitFor(() => expect(close).toHaveFocus());
  return { trigger, dialog, close };
};

export const Anchored: Story = {
  globals: { viewport: { value: "anchored", isRotated: false } },
  play: async (context) => {
    const { dialog, trigger, close } = await openDetails(context);
    await expect(dialog).toHaveAttribute("data-presentation", "popover");
    await expect(dialog).not.toHaveAttribute("aria-modal", "true");
    await context.userEvent.click(close);
    await waitFor(() => expect(trigger).toHaveFocus());
    await expect(context.args.onOpenChange).toHaveBeenLastCalledWith(false);
  },
};

export const ModalSheet: Story = {
  globals: { viewport: { value: "sheet", isRotated: false } },
  play: async (context) => {
    const { dialog, close } = await openDetails(context);
    await expect(dialog).toHaveAttribute("data-presentation", "sheet");
    await expect(dialog).toHaveAttribute("aria-modal", "true");
    await expectNoHorizontalOverflow(context.canvasElement);
    await context.userEvent.tab({ shift: true });
    const link = within(dialog).getByRole("link", {
      name: "Temperature sensor",
    });
    await expect(link).toHaveFocus();
    await context.userEvent.tab();
    await expect(close).toHaveFocus();
    await context.userEvent.click(link);
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    await expect(context.args.onOpenChange).toHaveBeenLastCalledWith(false);
  },
};
