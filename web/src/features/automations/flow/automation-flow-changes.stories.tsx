import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, fn } from "storybook/test";

import {
  porchWait,
  porchSuggestion,
} from "../../../../.storybook/automation-graph-fixtures";
import { AutomationFlow } from "./automation-flow";
import { flowMeta, node, placed } from "./flow-story-helpers";

const meta = {
  title: "Components/Automations/Flow/Draft changes",
  component: AutomationFlow,
  tags: ["ai-generated"],
  decorators: flowMeta.decorators,
  beforeEach: flowMeta.beforeEach,
  parameters: flowMeta.parameters,
  args: {
    document: porchSuggestion,
    saved: porchWait,
    suggestionPast: [porchWait],
    variant: "panel",
    mode: "edit",
    onChange: fn(),
    onFocusTarget: fn(),
    headingLevel: 2,
    showHeading: true,
  },
} satisfies Meta<typeof AutomationFlow>;
export default meta;
type Story = StoryObj<typeof meta>;

export const AfterSuggestion: Story = {
  play: async ({ canvasElement }) => {
    await placed(canvasElement);
    await expect(node(canvasElement, "ready")).toHaveTextContent("Added");
    await expect(node(canvasElement, "pause")).toHaveTextContent("Changed");
  },
};
