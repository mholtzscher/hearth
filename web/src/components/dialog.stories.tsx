import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, waitFor, within } from "storybook/test";

import { expectNoHorizontalOverflow } from "../../.storybook/play.ts";
import { Button } from "./button.tsx";
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogTitle,
  DialogTrigger,
} from "./dialog.tsx";

const meta = {
  title: "Components/Dialog",
  component: Dialog,
  parameters: {
    docs: {
      description: {
        component:
          "A focused task in the browser top layer. Set presentation on Dialog to open it as a sheet.",
      },
    },
  },
} satisfies Meta<typeof Dialog>;
export default meta;
type Story = StoryObj<typeof meta>;

const Details = ({ sheet = false }: { sheet?: boolean }) => (
  <Dialog presentation={sheet ? "sheet" : "dialog"}>
    <DialogTrigger render={<Button variant="outline" />}>
      View details
    </DialogTrigger>
    <DialogContent>
      <DialogTitle>Room details</DialogTitle>
      <DialogDescription>Living room, downstairs.</DialogDescription>
      <DialogFooter>
        <DialogClose render={<Button variant="outline" />}>Cancel</DialogClose>
        <DialogClose render={<Button />}>Done</DialogClose>
      </DialogFooter>
    </DialogContent>
  </Dialog>
);

export const Keyboard: Story = {
  render: () => <Details />,
  play: async ({ canvas, userEvent }) => {
    const trigger = canvas.getByRole("button", { name: "View details" });
    await userEvent.click(trigger);
    const dialog = await canvas.findByRole("dialog", { name: "Room details" });
    await expect(dialog).toHaveAccessibleDescription(
      "Living room, downstairs."
    );
    const first = within(dialog).getByRole("button", { name: "Cancel" });
    const last = within(dialog).getByRole("button", { name: "Done" });
    await waitFor(() => expect(first).toHaveFocus());
    await userEvent.tab({ shift: true });
    await expect(last).toHaveFocus();
    await userEvent.tab();
    await expect(first).toHaveFocus();
    await userEvent.keyboard("{Escape}");
    await waitFor(() => expect(trigger).toHaveFocus());
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
  },
};

export const OutsidePress: Story = {
  tags: ["ai-generated"],
  render: () => <Details />,
  play: async ({ canvas, canvasElement, userEvent }) => {
    const trigger = canvas.getByRole("button", { name: "View details" });
    await userEvent.click(trigger);
    const dialog = await canvas.findByRole("dialog", { name: "Room details" });
    const backdrop = canvasElement.querySelector<HTMLElement>(
      '[data-slot="dialog-backdrop"]'
    );
    if (!backdrop) {
      throw new Error("Missing modal backdrop");
    }
    await userEvent.click(backdrop);
    await waitFor(() => expect(trigger).toHaveFocus());
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
  },
};

export const Centered: Story = {
  render: () => <Details />,
  play: async ({ canvas, userEvent }) => {
    await userEvent.click(canvas.getByRole("button", { name: "View details" }));
    const dialog = await canvas.findByRole("dialog", { name: "Room details" });
    await expect(dialog.matches(":popover-open")).toBe(true);
    await expect(dialog).toBeVisible();
    const style = getComputedStyle(dialog);
    await expect(dialog.getBoundingClientRect().width).toBeCloseTo(
      Math.min(460, window.innerWidth - 40),
      1
    );
    await Promise.all(
      Object.entries({
        backgroundColor: "rgb(21, 21, 21)",
        borderColor: "rgb(44, 44, 44)",
        borderWidth: "1px",
        borderStyle: "solid",
        borderRadius: "12px",
        padding: "24px",
        fontSize: "14px",
      }).map(([property, value]) =>
        expect(
          style.getPropertyValue(
            property.replaceAll(
              /[A-Z]/gu,
              (letter) => `-${letter.toLowerCase()}`
            )
          ),
          property
        ).toBe(value)
      )
    );
    await expect(style.fontFamily).toContain("Figtree Variable");
    await expect(style.boxShadow).toContain(
      "rgba(0, 0, 0, 0.533) 0px 18px 60px 0px"
    );
  },
};

export const PhoneSheet: Story = {
  globals: { viewport: { value: "phone", isRotated: false } },
  render: () => <Details sheet />,
  play: async ({ canvas, canvasElement, userEvent }) => {
    await userEvent.click(canvas.getByRole("button", { name: "View details" }));
    const dialog = await canvas.findByRole("dialog", { name: "Room details" });
    await expect(dialog).toHaveAttribute("data-presentation", "sheet");
    await waitFor(() =>
      expect(dialog.getBoundingClientRect().bottom).toBeCloseTo(
        window.innerHeight,
        0
      )
    );
    await expect(getComputedStyle(dialog).borderBottomLeftRadius).toBe("0px");
    await expectNoHorizontalOverflow(canvasElement);
  },
};
