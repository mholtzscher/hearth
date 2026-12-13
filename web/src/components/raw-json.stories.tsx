import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, waitFor } from "storybook/test";

import { RawJson } from "./raw-json.tsx";

const meta = {
  title: "Components/RawJson",
  component: RawJson,
  tags: ["ai-generated"],
  args: {
    value: { name: "Living room", value: 21.5 },
    title: "Raw reading JSON",
  },
} satisfies Meta<typeof RawJson>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Expand: Story = {
  name: "Motion · Raw JSON disclosure",
  tags: ["motion"],
  play: async ({ canvas, userEvent }) => {
    const toggle = canvas.getByRole("button", { name: "Raw reading JSON" });
    const chevron = toggle.querySelector('[data-slot="raw-json-chevron"]');
    if (!chevron) {
      throw new Error("Missing Raw JSON chevron");
    }
    await userEvent.click(toggle);
    await expect(toggle).toHaveAttribute("aria-expanded", "true");
    const panel = canvas.getByRole("region", { name: "Raw reading JSON" });
    await expect(panel).toHaveTextContent('"Living room"');
    const reduced = window.matchMedia(
      "(prefers-reduced-motion: reduce)"
    ).matches;
    await expect(getComputedStyle(panel).transitionProperty).toBe(
      reduced ? "none" : "height"
    );
    if (reduced) {
      await expect(getComputedStyle(chevron).transitionProperty).toBe("none");
    }
    await waitFor(() => {
      expect(getComputedStyle(chevron).rotate).toBe("180deg");
      expect(panel.clientHeight).toBeGreaterThan(0);
      expect(panel.clientHeight).toBe(panel.scrollHeight);
    });
  },
};
export const PageSection: Story = {
  args: { headingLevel: 2 },
  play: async ({ canvas, userEvent }) => {
    await expect(
      canvas.getByRole("heading", { level: 2, name: "Raw reading JSON" })
    ).toBeVisible();
    const toggle = canvas.getByRole("button", { name: "Raw reading JSON" });
    toggle.focus();
    await userEvent.keyboard("{Enter}");
    await expect(toggle).toHaveAttribute("aria-expanded", "true");
    const panel = canvas.getByRole("region", { name: "Raw reading JSON" });
    await expect(toggle).toHaveAttribute("aria-controls", panel.id);
    await userEvent.keyboard(" ");
    await expect(toggle).toHaveAttribute("aria-expanded", "false");
    await expect(toggle).toHaveFocus();
    await waitFor(() => expect(panel).not.toBeInTheDocument());
  },
};
