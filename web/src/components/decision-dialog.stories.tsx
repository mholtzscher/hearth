import type { Meta, StoryObj } from "@storybook/react-vite";
import { useState } from "react";
import { expect, waitFor, within } from "storybook/test";

import { expectNoHorizontalOverflow } from "../../.storybook/play.ts";
import { Button } from "./button.tsx";
import {
  DecisionDialog,
  DecisionDialogCancel,
  DecisionDialogDescription,
} from "./decision-dialog.tsx";
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogTitle,
  DialogTrigger,
} from "./dialog.tsx";

const meta = {
  title: "Components/DecisionDialog",
  component: DecisionDialog,
  tags: ["ai-generated"],
  parameters: {
    docs: {
      description: {
        component:
          "Mount to ask for a decision. Use DecisionDialogCancel for the safe answer; Escape takes the same path.",
      },
    },
  },
} satisfies Meta<typeof DecisionDialog>;
export default meta;
type Story = StoryObj<typeof Decision>;

const Decision = () => {
  const [open, setOpen] = useState(false);
  const [pending, setPending] = useState(false);
  return (
    <>
      <Button variant="outline" onClick={() => setOpen(true)}>
        Remove dashboard
      </Button>
      {open && (
        <DecisionDialog
          title="Remove this dashboard?"
          onClose={() => setOpen(false)}
          pending={pending}
        >
          <DecisionDialogDescription>
            This cannot be undone.
          </DecisionDialogDescription>
          <DialogFooter>
            <DecisionDialogCancel
              render={<Button variant="outline" disabled={pending} />}
            >
              Cancel
            </DecisionDialogCancel>
            <Button
              variant="destructive"
              disabled={pending}
              onClick={() => setPending(true)}
            >
              {pending ? "Removing…" : "Delete dashboard"}
            </Button>
          </DialogFooter>
        </DecisionDialog>
      )}
    </>
  );
};

export const ProgrammaticDecision: Story = {
  globals: { viewport: { value: "phone", isRotated: false } },
  render: () => <Decision />,
  play: async ({ canvas, canvasElement, userEvent }) => {
    const trigger = canvas.getByRole("button", { name: "Remove dashboard" });
    await userEvent.click(trigger);
    const alert = await canvas.findByRole("alertdialog", {
      name: "Remove this dashboard?",
    });
    await expect(alert.matches(":popover-open")).toBe(true);
    await expect(alert).toHaveAccessibleDescription("This cannot be undone.");
    const rect = alert.getBoundingClientRect();
    await expect((rect.top + rect.bottom) / 2).toBeCloseTo(
      window.innerHeight / 2,
      0
    );
    await expectNoHorizontalOverflow(canvasElement);
    const cancel = within(alert).getByRole("button", { name: "Cancel" });
    await waitFor(() => expect(cancel).toHaveFocus());
    const backdrop = canvasElement.querySelector<HTMLElement>(
      '[data-slot="alert-dialog-backdrop"]'
    );
    if (!backdrop) {
      throw new Error("Missing decision backdrop");
    }
    await userEvent.click(backdrop);
    await expect(alert).toBeVisible();
    await userEvent.keyboard("{Escape}");
    await waitFor(() => expect(trigger).toHaveFocus());
    await expect(canvas.queryByRole("alertdialog")).not.toBeInTheDocument();
  },
};

export const NestedEscape: Story = {
  render: () => (
    <Dialog>
      <DialogTrigger render={<Button />}>Edit dashboard</DialogTrigger>
      <DialogContent>
        <DialogTitle>Dashboard settings</DialogTitle>
        <Decision />
      </DialogContent>
    </Dialog>
  ),
  play: async ({ canvas, userEvent }) => {
    const edit = canvas.getByRole("button", { name: "Edit dashboard" });
    await userEvent.click(edit);
    const remove = await canvas.findByRole("button", {
      name: "Remove dashboard",
    });
    await userEvent.click(remove);
    await canvas.findByRole("alertdialog");
    await userEvent.keyboard("{Escape}");
    await waitFor(() => expect(remove).toHaveFocus());
    await expect(canvas.queryByRole("alertdialog")).not.toBeInTheDocument();
    await expect(
      canvas.getByRole("dialog", { name: "Dashboard settings" })
    ).toBeVisible();
    await userEvent.keyboard("{Escape}");
    await waitFor(() => expect(edit).toHaveFocus());
  },
};

export const Pending: Story = {
  render: () => <Decision />,
  play: async ({ canvas, userEvent }) => {
    await userEvent.click(
      canvas.getByRole("button", { name: "Remove dashboard" })
    );
    await userEvent.click(
      await canvas.findByRole("button", { name: "Delete dashboard" })
    );
    await expect(canvas.getByRole("button", { name: "Cancel" })).toBeDisabled();
    await userEvent.keyboard("{Escape}");
    await expect(canvas.getByRole("alertdialog")).toBeVisible();
    await expect(
      canvas.getByRole("button", { name: "Removing…" })
    ).toBeDisabled();
  },
};
