import type { Meta, StoryObj } from "@storybook/react-vite";
import { useState } from "react";
import { expect, waitFor } from "storybook/test";

import {
  expectDisabledField,
  expectFieldFocus,
  expectFieldSize,
  expectInvalidField,
} from "./field-story-assertions.ts";
import { Textarea } from "./textarea.tsx";

const meta = {
  title: "Components/Textarea",
  component: Textarea,
  tags: ["ai-generated"],
  args: {
    "aria-label": "Dashboard note",
    placeholder: "What matters at home?",
  },
} satisfies Meta<typeof Textarea>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Editable: Story = {
  play: async ({ canvas, userEvent }) => {
    const input = canvas.getByRole("textbox", { name: "Dashboard note" });
    await userEvent.type(input, "Check the front door before bed.");
    await expect(input).toHaveValue("Check the front door before bed.");
  },
};

const MessageDraft = () => {
  const [draft, setDraft] = useState("");
  const [sent, setSent] = useState<string[]>([]);
  return (
    <>
      <Textarea
        aria-label="Message"
        autoResize
        className="max-h-[calc(6lh+18px)] min-h-[calc(1lh+18px)] resize-none"
        maxLength={4000}
        rows={1}
        value={draft}
        onChange={(event) => setDraft(event.target.value)}
        submitShortcut="enter"
        onSubmit={(message) => {
          setSent((messages) => [...messages, message]);
          setDraft("");
        }}
      />
      <output>
        {sent.length} sent: {sent.at(-1)}
      </output>
    </>
  );
};

export const Composer: Story = {
  render: () => <MessageDraft />,
  play: async ({ canvas, userEvent }) => {
    const input = canvas.getByRole("textbox", { name: "Message" });
    const initialHeight = input.clientHeight;
    await userEvent.type(input, "Hall{Shift>}{Enter}{/Shift}Lights");
    await expect(input).toHaveValue("Hall\nLights");
    await waitFor(() =>
      expect(input.clientHeight).toBeGreaterThan(initialHeight)
    );
    await userEvent.keyboard("{Enter}");
    await expect(canvas.getByRole("status")).toHaveTextContent(
      "1 sent: Hall Lights"
    );
    await expect(input).toHaveValue("");
    await waitFor(() => expect(input.clientHeight).toBe(initialHeight));
  },
};
export const Invalid: Story = {
  args: { "aria-invalid": true },
  play: async ({ canvas }) => {
    await expectInvalidField(canvas.getByRole("textbox"));
  },
};
export const Disabled: Story = {
  args: { disabled: true, defaultValue: "No changes allowed." },
  play: async ({ canvas }) => {
    await expectDisabledField(canvas.getByRole("textbox"));
  },
};

export const KeyboardFocus: Story = {
  args: { rows: 1 },
  play: async ({ canvas, userEvent }) => {
    await userEvent.tab();
    const input = canvas.getByRole("textbox", { name: "Dashboard note" });
    await expectFieldSize(input, "44px");
    await expect(getComputedStyle(input).minHeight).toBe("44px");
    await expectFieldFocus(input);
  },
};

export const Multiline: Story = {
  args: {
    rows: 4,
    defaultValue: "Check the front door.\nTurn off the kitchen lights.",
  },
  play: async ({ canvas, userEvent }) => {
    const input = canvas.getByRole("textbox", { name: "Dashboard note" });
    await userEvent.clear(input);
    await userEvent.type(
      input,
      "Check the front door.{Enter}Turn off the kitchen lights."
    );
    await expect(input).toHaveValue(
      "Check the front door.\nTurn off the kitchen lights."
    );
    await expect(getComputedStyle(input).height).toBe("102px");
  },
};

export const ReadOnly: Story = {
  args: { readOnly: true, defaultValue: "Keep the hall light on." },
  play: async ({ canvas, userEvent }) => {
    const input = canvas.getByRole("textbox", { name: "Dashboard note" });
    await userEvent.type(input, "Changed");
    await expect(input).toHaveValue("Keep the hall light on.");
  },
};
