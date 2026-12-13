import type { Meta, StoryObj } from "@storybook/react-vite";
import { ChevronRightIcon } from "lucide-react";
import { expect } from "storybook/test";

import {
  Collapsible,
  CollapsiblePanel,
  CollapsibleTrigger,
} from "./collapsible.tsx";

const meta = {
  title: "Components/Collapsible",
  component: Collapsible,
  tags: ["ai-generated"],
  render: (args) => (
    <Collapsible {...args}>
      <CollapsibleTrigger>Observed State</CollapsibleTrigger>
      <CollapsiblePanel hiddenUntilFound>
        Living room · 21.5 °C
      </CollapsiblePanel>
    </Collapsible>
  ),
} satisfies Meta<typeof Collapsible>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Expanded: Story = {
  args: { defaultOpen: true },
  play: async ({ canvas, userEvent }) => {
    const trigger = canvas.getByRole("button", { name: "Observed State" });
    const reading = canvas.getByText("Living room · 21.5 °C");
    await expect(reading).toBeVisible();
    const marker = getComputedStyle(trigger, "::before");
    await expect(marker.content).toBe('""');
    await expect(marker.display).toBe("inline-block");
    await expect(
      Number(marker.borderInlineStartWidth.replace(/px$/u, ""))
    ).toBeGreaterThan(0);
    await expect(marker.rotate).toBe("90deg");
    await userEvent.click(trigger);
    await expect(trigger).toHaveAttribute("aria-expanded", "false");
    await expect(getComputedStyle(trigger, "::before").rotate).toBe("none");
    await expect(reading).toHaveAttribute("hidden", "until-found");
    await userEvent.click(trigger);
    await expect(reading).toBeVisible();
  },
};

export const CustomChevron: Story = {
  render: () => (
    <Collapsible>
      <CollapsibleTrigger
        marker={false}
        className="group flex w-fit items-center gap-2"
      >
        Observed State
        <ChevronRightIcon
          aria-hidden="true"
          className="size-4 group-data-open:rotate-90"
        />
      </CollapsibleTrigger>
      <CollapsiblePanel>Living room · 21.5 °C</CollapsiblePanel>
    </Collapsible>
  ),
  play: async ({ canvas, userEvent }) => {
    const trigger = canvas.getByRole("button", { name: "Observed State" });
    await expect(getComputedStyle(trigger, "::before").content).toBe("none");
    await userEvent.click(trigger);
    await expect(getComputedStyle(trigger, "::before").content).toBe("none");
    await expect(canvas.getByText("Living room · 21.5 °C")).toBeVisible();
  },
};

export const Disabled: Story = {
  args: { disabled: true },
  play: async ({ canvas, userEvent }) => {
    const trigger = canvas.getByRole("button", { name: "Observed State" });
    await userEvent.tab();
    await expect(trigger).toHaveFocus();
    await expect(trigger).toHaveAttribute("aria-disabled", "true");
    await userEvent.keyboard("{Enter}");
    await expect(trigger).toHaveAttribute("aria-expanded", "false");
    await userEvent.keyboard(" ");
    await expect(trigger).toHaveAttribute("aria-expanded", "false");
    await userEvent.click(trigger);
    await expect(trigger).toHaveAttribute("aria-expanded", "false");
  },
};
