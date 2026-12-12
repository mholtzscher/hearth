import type { Meta, StoryObj } from "@storybook/react-vite";
import { http, HttpResponse } from "msw";
import { expect, waitFor } from "storybook/test";

import { deviceId, entityId, fixtureEntity } from "../../.storybook/fixtures";
import EntitiesPage from "./entities-page";

const meta = {
  title: "Pages/EntitiesPage",
  component: EntitiesPage,
  tags: ["ai-generated"],
  parameters: {
    route: { path: "/entities", entry: "/entities" },
    docs: {
      description: {
        component:
          "The debug dashboard's Entity list. It takes no props; routing and synthetic Core HTTP responses supply its context.",
      },
    },
  },
} satisfies Meta<typeof EntitiesPage>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Loaded: Story = {
  play: async ({ canvas }) => {
    await expect(
      await canvas.findByRole("link", { name: "Office plug" })
    ).toHaveAttribute("href", `/entities/${entityId(4)}`);
    await expect(
      canvas.getByRole("link", { name: "Front door" })
    ).toBeVisible();
  },
};
/** Apply a real device_id filter instead of replacing the table in the story. */
export const FilterByDevice: Story = {
  play: async ({ canvas, userEvent }) => {
    await canvas.findByRole("link", { name: "Front door" });
    await userEvent.type(
      canvas.getByRole("textbox", { name: "device_id filter" }),
      deviceId(2)
    );
    await userEvent.click(canvas.getByRole("button", { name: "Apply" }));
    await waitFor(() => {
      expect(
        canvas.getByRole("link", { name: "Lamp brightness" })
      ).toBeVisible();
      expect(
        canvas.queryByRole("link", { name: "Front door" })
      ).not.toBeInTheDocument();
    });
  },
};
export const Empty: Story = {
  beforeEach: ({ msw }) => {
    msw.use(
      http.get("/v1/entities", () =>
        HttpResponse.json({ items: [], next_cursor: null })
      )
    );
  },
  play: async ({ canvas }) => {
    await expect(await canvas.findByText("No entities.")).toBeVisible();
  },
};
export const ReadFailed: Story = {
  beforeEach: ({ msw }) => {
    msw.use(
      http.get("/v1/entities", () =>
        HttpResponse.json(
          { detail: "Entity list unavailable" },
          { status: 503 }
        )
      )
    );
  },
  play: async ({ canvas }) => {
    await expect(await canvas.findByRole("alert")).toHaveTextContent(
      "Entity list unavailable"
    );
  },
};

export const RefreshFailed: Story = {
  beforeEach: ({ msw }) => {
    let loaded = false;
    msw.use(
      http.get("/v1/entities", () => {
        if (loaded) {
          return new HttpResponse(null, { status: 503 });
        }
        loaded = true;
        return HttpResponse.json({ items: [fixtureEntity(4)] });
      })
    );
  },
  play: async ({ canvas, userEvent }) => {
    await canvas.findByRole("link", { name: "Office plug" });
    await userEvent.click(canvas.getByRole("button", { name: "Refresh" }));
    await expect(await canvas.findByRole("alert")).toHaveTextContent(
      "HTTP 503"
    );
    await expect(canvas.getByText(/Entities not refreshed/u)).toBeVisible();
    await expect(
      canvas.getByRole("link", { name: "Office plug" })
    ).toBeVisible();
  },
};
