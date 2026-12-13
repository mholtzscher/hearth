import type { Meta, StoryObj } from "@storybook/react-vite";
import { http, HttpResponse } from "msw";
import { expect, fn, within } from "storybook/test";

import { dashboardDefinition } from "../../../../.storybook/fixtures";
import { ViewEditor } from "./view-editor";

const meta = {
  title: "Components/Editors/ViewEditor",
  component: ViewEditor,
  tags: ["ai-generated"],
  args: {
    definition: dashboardDefinition,
    onChange: fn(),
    onValidityChange: fn(),
  },
  parameters: {
    docs: {
      description: {
        component:
          "Edits a local validated definition. Draft changes are not persisted until the owning workspace saves.",
      },
    },
  },
} satisfies Meta<typeof ViewEditor>;
export default meta;
type Story = StoryObj<typeof meta>;

export const RenameDraft: Story = {
  play: async ({ canvas, userEvent, args }) => {
    const title = canvas.getByRole("textbox", { name: "Dashboard title" });
    await userEvent.clear(title);
    await userEvent.type(title, "Evening overview");
    await expect(args.onChange).toHaveBeenLastCalledWith(
      expect.objectContaining({ title: "Evening overview" })
    );
    await expect(args.onValidityChange).toHaveBeenLastCalledWith(true);
  },
};
export const InvalidTitle: Story = {
  play: async ({ canvas, userEvent, args }) => {
    await userEvent.clear(
      canvas.getByRole("textbox", { name: "Dashboard title" })
    );
    await expect(
      canvas.getByRole("textbox", { name: "Dashboard title" })
    ).toHaveAttribute("aria-invalid", "true");
    await expect(args.onValidityChange).toHaveBeenLastCalledWith(false);
    await expect(
      canvas.getByText("Use 1–80 characters for the dashboard title.")
    ).toBeVisible();
  },
};
export const InvalidHeading: Story = {
  play: async ({ canvas, userEvent, args }) => {
    const trigger = canvas.getByRole("button", { name: "Heading · heading" });
    await userEvent.click(trigger);
    const panelId = trigger.getAttribute("aria-controls");
    const panel =
      panelId &&
      trigger.ownerDocument.querySelector<HTMLElement>(
        `#${CSS.escape(panelId)}`
      );
    if (!panel) {
      throw new Error("The heading editor did not render");
    }
    const text = within(panel).getByRole("textbox", { name: "Text" });
    await userEvent.clear(text);
    await userEvent.click(trigger);
    await expect(trigger).toHaveAttribute("aria-expanded", "false");
    await expect(trigger).toHaveAccessibleName(
      "Heading · heading · Fix invalid fields"
    );
    await userEvent.click(trigger);
    await expect(within(panel).getByRole("textbox", { name: "Text" })).toBe(
      text
    );
    await expect(text).toHaveValue("");
    await expect(text).toHaveAccessibleDescription(
      "Use 1–120 characters for this heading."
    );
    await expect(canvas.getByText(/Fix invalid fields/u)).toBeVisible();
    await expect(
      canvas.getByText("Use 1–120 characters for this heading.")
    ).toBeVisible();
    await expect(args.onValidityChange).toHaveBeenLastCalledWith(false);
  },
};
export const GridColumns: Story = {
  play: async ({ canvas, userEvent, args }) => {
    await userEvent.click(
      canvas.getByRole("button", { name: "Grid · readings" })
    );
    const columns = canvas.getByRole("combobox", { name: "Columns" });
    await expect(columns).toHaveTextContent("3");
    await userEvent.click(columns);
    await userEvent.click(await canvas.findByRole("option", { name: "2" }));
    await expect(columns).toHaveTextContent("2");
    await expect(args.onChange).toHaveBeenLastCalledWith({
      ...dashboardDefinition,
      spec: {
        ...dashboardDefinition.spec,
        elements: {
          ...dashboardDefinition.spec.elements,
          readings: {
            ...dashboardDefinition.spec.elements.readings,
            props: { columns: 2 },
          },
        },
      },
    });
  },
};
export const ChoicesUnavailable: Story = {
  beforeEach: ({ msw }) => {
    msw.use(
      http.get("/v1/entities", () =>
        HttpResponse.json({ detail: "Unavailable" }, { status: 503 })
      )
    );
  },
  play: async ({ canvas }) => {
    await expect(await canvas.findByRole("status")).toHaveTextContent(
      "Sensor list unavailable; existing selections are preserved."
    );
  },
};
