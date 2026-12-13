import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, fn, waitFor } from "storybook/test";

import { Button } from "./button";
import { Menu, MenuContent, MenuItem, MenuTrigger } from "./menu";

const meta = {
  title: "Components/Menu",
  component: Menu,
  tags: ["ai-generated"],
  args: {
    onAction: fn(),
    children: (
      <>
        <MenuTrigger render={<Button variant="outline" />}>
          Add a Step
        </MenuTrigger>
        <MenuContent className="w-52">
          <MenuItem value="wait">Wait</MenuItem>
          <MenuItem value="message" disabled>
            Message
          </MenuItem>
          <MenuItem value="check">Check</MenuItem>
        </MenuContent>
      </>
    ),
  },
} satisfies Meta<typeof Menu>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Keyboard: Story = {
  play: async ({ args, canvas, userEvent }) => {
    const trigger = canvas.getByRole("button", { name: "Add a Step" });
    trigger.focus();
    await userEvent.keyboard("{ArrowDown}");
    const wait = await canvas.findByRole("menuitem", { name: "Wait" });
    await waitFor(() => expect(wait).toHaveFocus());
    await userEvent.keyboard("{ArrowDown}");
    const message = canvas.getByRole("menuitem", { name: "Message" });
    await expect(message).toHaveFocus();
    await expect(message).toHaveAttribute("aria-disabled", "true");
    await userEvent.keyboard("{Enter}");
    await expect(args.onAction).not.toHaveBeenCalled();
    await userEvent.keyboard("{ArrowDown}");
    await expect(canvas.getByRole("menuitem", { name: "Check" })).toHaveFocus();
    await userEvent.keyboard("{Enter}");
    await expect(args.onAction).toHaveBeenCalledTimes(1);
    await expect(args.onAction).toHaveBeenCalledWith(
      "check",
      // Enter activates the item through a synthetic, zero-detail click.
      expect.objectContaining({
        source: "programmatic",
        event: expect.objectContaining({ type: "click", detail: 0 }),
      })
    );
    await waitFor(() => expect(trigger).toHaveFocus());
    await expect(canvas.queryByRole("menu")).toBeNull();
  },
};

export const Dismissal: Story = {
  play: async ({ args, canvas, userEvent }) => {
    const trigger = canvas.getByRole("button", { name: "Add a Step" });
    await userEvent.click(trigger);
    await canvas.findByRole("menu");
    await userEvent.keyboard("{Escape}");
    await waitFor(() => expect(trigger).toHaveFocus());
    await userEvent.keyboard("{ArrowUp}");
    const last = await canvas.findByRole("menuitem", { name: "Check" });
    await waitFor(() => expect(last).toHaveFocus());
    await userEvent.tab();
    await waitFor(() => expect(canvas.queryByRole("menu")).toBeNull());
    await expect(last).not.toHaveFocus();
    await expect(args.onAction).not.toHaveBeenCalled();
  },
};

export const PendingAction: Story = {
  play: async ({ mount, userEvent }) => {
    const request = Promise.withResolvers<boolean>();
    const save = fn(() => request.promise);
    const canvas = await mount(
      <Menu>
        <MenuTrigger render={<Button variant="outline" />}>
          More actions
        </MenuTrigger>
        <MenuContent>
          <MenuItem onSelect={save}>Save as a new Automation</MenuItem>
        </MenuContent>
      </Menu>
    );
    const trigger = canvas.getByRole("button", { name: "More actions" });
    await userEvent.click(trigger);
    const item = await canvas.findByRole("menuitem", {
      name: "Save as a new Automation",
    });
    await userEvent.click(item);
    await expect(item).toHaveAttribute("aria-busy", "true");
    await expect(item).toHaveAttribute("aria-disabled", "true");
    await userEvent.click(item);
    await expect(save).toHaveBeenCalledTimes(1);
    request.resolve(true);
    await waitFor(() => expect(canvas.queryByRole("menu")).toBeNull());
    await expect(trigger).toHaveFocus();
  },
};
