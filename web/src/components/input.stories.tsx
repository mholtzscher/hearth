import type { Meta, StoryObj } from "@storybook/react-vite";
import { useState } from "react";
import { expect, waitFor } from "storybook/test";

import { expectNoHorizontalOverflow } from "../../.storybook/play.ts";
import { Button } from "./button.tsx";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogTitle,
  DialogTrigger,
} from "./dialog.tsx";
import {
  expectDisabledField,
  expectFieldFocus,
  expectFieldSize,
  expectInvalidField,
} from "./field-story-assertions.ts";
import { Input } from "./input.tsx";

const meta = {
  title: "Components/Input",
  component: Input,
  tags: ["ai-generated"],
  args: { "aria-label": "Dashboard name", placeholder: "Morning overview" },
} satisfies Meta<typeof Input>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Editable: Story = {
  play: async ({ canvas, userEvent }) => {
    const input = canvas.getByRole("textbox", { name: "Dashboard name" });
    await userEvent.type(input, "Living room");
    await expect(input).toHaveValue("Living room");
  },
};

const DraftEditor = () => {
  const [draft, setDraft] = useState("");
  return (
    <Dialog>
      <DialogTrigger render={<Button />}>Edit dashboard</DialogTrigger>
      <DialogContent>
        <DialogTitle>Edit dashboard</DialogTitle>
        <DialogDescription>Choose a name for this dashboard.</DialogDescription>
        <Input
          aria-label="Dashboard name"
          value={draft}
          onChange={(event) => setDraft(event.target.value)}
        />
      </DialogContent>
    </Dialog>
  );
};

export const EscapeKeepsDraft: Story = {
  render: () => <DraftEditor />,
  play: async ({ canvas, userEvent }) => {
    const trigger = canvas.getByRole("button", { name: "Edit dashboard" });
    const field = () =>
      canvas.findByRole("textbox", { name: "Dashboard name" });
    await userEvent.click(trigger);
    await userEvent.type(await field(), "Living room");
    await userEvent.keyboard("{Escape}");
    await waitFor(() => expect(trigger).toHaveFocus());
    await userEvent.click(trigger);
    await expect(await field()).toHaveValue("Living room");
  },
};

export const UnfinishedThreshold: Story = {
  args: {
    "aria-label": "Lower threshold",
    inputMode: "decimal",
    "aria-invalid": true,
  },
  play: async ({ canvas, userEvent }) => {
    const input = canvas.getByRole("textbox", { name: "Lower threshold" });
    await userEvent.type(input, "-.");
    await userEvent.tab();
    await expect(input).toHaveValue("-.");
    await expectInvalidField(input);
  },
};
export const Invalid: Story = {
  args: { defaultValue: "", "aria-invalid": true },
  play: async ({ canvas }) => {
    await expectInvalidField(canvas.getByRole("textbox"));
  },
};
export const Disabled: Story = {
  args: { defaultValue: "Living room", disabled: true },
  play: async ({ canvas }) => {
    await expectDisabledField(canvas.getByRole("textbox"));
  },
};

export const Sizes: Story = {
  render: () => (
    <div className="grid gap-3">
      <Input aria-label="Default size" placeholder="Default" />
      <Input size="touch" aria-label="Touch size" placeholder="Touch" />
      <Input size="auto" aria-label="Automatic size" placeholder="Automatic" />
    </div>
  ),
  play: async ({ canvas, canvasElement }) => {
    await expectFieldSize(
      canvas.getByRole("textbox", { name: "Default size" }),
      "32px"
    );
    await expectFieldSize(
      canvas.getByRole("textbox", { name: "Touch size" }),
      "44px"
    );
    await expectFieldSize(
      canvas.getByRole("textbox", { name: "Automatic size" }),
      matchMedia("(pointer: coarse)").matches ? "44px" : "32px"
    );
    await expectNoHorizontalOverflow(canvasElement);
  },
};

export const KeyboardFocus: Story = {
  args: { size: "touch" },
  play: async ({ canvas, userEvent }) => {
    await userEvent.tab();
    const input = canvas.getByRole("textbox", { name: "Dashboard name" });
    await expectFieldSize(input, "44px");
    await expectFieldFocus(input);
  },
};

export const ReadOnly: Story = {
  args: { readOnly: true, defaultValue: "Living room" },
  play: async ({ canvas, userEvent }) => {
    const input = canvas.getByRole("textbox", { name: "Dashboard name" });
    await userEvent.type(input, "Changed");
    await expect(input).toHaveValue("Living room");
  },
};

export const Search: Story = {
  args: { type: "search", "aria-label": "Search Device facts" },
  play: async ({ canvas, userEvent }) => {
    const input = canvas.getByRole("searchbox", {
      name: "Search Device facts",
    });
    await userEvent.type(input, "temperature");
    await expect(input).toHaveValue("temperature");
    await userEvent.clear(input);
    await expect(input).toHaveValue("");
  },
};
