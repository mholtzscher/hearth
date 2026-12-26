import type { Meta, StoryObj } from "@storybook/react-vite";
import { http, HttpResponse } from "msw";
import { expect } from "storybook/test";

import AdaptersPage from "./adapters-page";

const adapter = {
  id: "kitchen",
  health: {
    status: "healthy",
    source: "runtime",
    runtime: {
      id: "run_01890f47-7a6b-7c4d-8e9f-0123456789ab",
      status: "online",
      software_name: "hearth-simulator",
      software_version: "1.2.3",
      claimed_at: "2025-12-31T23:59:58Z",
    },
    since: "2026-01-01T00:00:00Z",
    evidence_at: "2026-01-01T00:00:00Z",
  },
};

const meta = {
  title: "Pages/AdaptersPage",
  component: AdaptersPage,
  tags: ["ai-generated"],
  beforeEach: ({ msw }) => {
    msw.use(
      http.get("/v1/adapters", () => HttpResponse.json({ items: [adapter] })),
      http.get("/v1/adapters/kitchen", () => HttpResponse.json(adapter)),
      http.get("/v1/adapters/kitchen/health/history", () =>
        HttpResponse.json({ items: [] })
      )
    );
  },
} satisfies Meta<typeof AdaptersPage>;
export default meta;
type Story = StoryObj<typeof meta>;

export const SelectAdapter: Story = {
  play: async ({ canvas, userEvent }) => {
    await userEvent.click(await canvas.findByText("runtime"));
    await expect(
      await canvas.findByRole("table", { name: "Adapter health history" })
    ).toBeVisible();
    await expect(canvas.getByText("Activated")).toBeVisible();
    await expect(
      canvas.getByText(adapter.health.runtime.claimed_at)
    ).toBeVisible();
    await userEvent.click(canvas.getByRole("button", { name: "Reset" }));
    await expect(
      canvas.queryByRole("heading", { name: "Health history" })
    ).toBeNull();
    await userEvent.tab();
    const button = canvas.getByRole("button", { name: "kitchen" });
    await expect(button).toHaveFocus();
    await expect(getComputedStyle(button).outlineStyle).toBe("solid");
    await userEvent.keyboard(" ");
    await expect(
      await canvas.findByRole("table", { name: "Adapter health history" })
    ).toBeVisible();
  },
};
