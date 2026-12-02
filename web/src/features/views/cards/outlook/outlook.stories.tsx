import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect } from "storybook/test";

import { entityId } from "../../../../../.storybook/fixtures";
import { BoundOutlook } from "./outlook";

const meta = {
  title: "Components/Cards/Outlook",
  component: BoundOutlook,
  tags: ["ai-generated"],
  args: {
    label: "Allergy outlook",
    source: {
      kind: "entity-state",
      entity_id: entityId(801),
      entity_type: "hearth.dailyoutlook/v1",
    },
  },
} satisfies Meta<typeof BoundOutlook>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Allergy: Story = {
  play: async ({ canvas }) => {
    await expect(
      await canvas.findByRole("listitem", { name: "Ragweed Pollen" })
    ).toHaveTextContent("No forecast");
  },
};
