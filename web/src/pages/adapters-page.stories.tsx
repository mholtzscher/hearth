import type { Meta, StoryObj } from "@storybook/react-vite";
import { http, HttpResponse } from "msw";
import { expect } from "storybook/test";

import AdaptersPage from "./adapters-page";

const adapter = {
  id: "kitchen",
  health: {
    status: "healthy",
    source: "runtime",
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
