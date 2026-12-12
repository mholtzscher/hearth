import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, waitFor } from "storybook/test";

import {
  goodnightDocument,
  hallwayDocument,
  porchDocument,
} from "../../../../.storybook/automation-graph-fixtures";
import { expectNoHorizontalOverflow } from "../../../../.storybook/play";
import { readAutomationDocument } from "../document";
import { AutomationFlow } from "./automation-flow";
import { cards, flowMeta, node, phone, placed } from "./flow-story-helpers";

const meta = {
  title: "Components/Automations/Flow/Plans",
  component: AutomationFlow,
  tags: ["ai-generated"],
  decorators: flowMeta.decorators,
  beforeEach: flowMeta.beforeEach,
  args: {
    document: hallwayDocument,
    variant: "panel",
    headingLevel: 2,
    showHeading: true,
  },
  parameters: {
    ...flowMeta.parameters,
    docs: {
      description: {
        component:
          "Realistic Automations drawn as plans on the React Flow canvas, read-only.",
      },
    },
  },
} satisfies Meta<typeof AutomationFlow>;
export default meta;
type Story = StoryObj<typeof meta>;

/** A schedule, an Only if with its dead end, then a straight line of Steps. */
export const Hallway: Story = {
  play: async ({ canvas, canvasElement }) => {
    await expect(
      await canvas.findByRole("region", { name: "Hallway light at dusk" })
    ).toBeVisible();
    await placed(canvasElement);
    await expect(
      await canvas.findByRole("article", {
        name: /^Only if: Lamp power is off/u,
      })
    ).toBeVisible();
    await expect(node(canvasElement, "#skip")).toHaveTextContent(
      "Nothing happens"
    );
  },
};

/** A check whose No side holds a nested check with an empty No side. */
export const Porch: Story = {
  args: { document: porchDocument },
  play: async ({ canvas, canvasElement }) => {
    await placed(canvasElement);
    const yes = node(canvasElement, "porch-on").getBoundingClientRect();
    const nested = node(canvasElement, "locked-up").getBoundingClientRect();
    // Yes is drawn left of No.
    await expect(yes.left).toBeLessThan(nested.left);
    await expect(
      canvas.getByText("Continue", { selector: "span" })
    ).toBeVisible();
  },
};

/** The long nightly routine: nested checks and a Choose, opened at its top. */
export const Goodnight: Story = {
  args: { document: goodnightDocument },
  play: async ({ canvasElement }) => {
    await placed(canvasElement);
    await waitFor(() => expect(cards(canvasElement)).toBeGreaterThan(15));
  },
};

/** What a new Automation starts as. */
export const NewAutomation: Story = {
  name: "New Automation",
  args: {
    document: readAutomationDocument(
      '{"name":"New Automation","enabled":false,"triggers":[],"steps":[{"id":"wait","kind":"delay","duration_ms":1000}]}'
    ),
  },
  play: async ({ canvas }) => {
    await expect(
      await canvas.findByRole("article", {
        name: /^When: Only when started by hand/u,
      })
    ).toBeVisible();
  },
};

/** In a conversation: read-only, sized to the plan, the wheel scrolls the page. */
export const Preview: Story = {
  args: { document: porchDocument, variant: "preview", showHeading: false },
  play: async ({ canvasElement }) => {
    await placed(canvasElement);
    const frame = canvasElement.querySelector<HTMLElement>(
      '[data-slot="automation-flow-canvas"]'
    );
    await expect(frame?.getBoundingClientRect().height).toBeLessThanOrEqual(
      480
    );
    await expect(
      canvasElement.querySelector('[data-slot="flow-insert"]')
    ).toBeNull();
  },
};

/** A long plan in a conversation fades out at 480px and says how to see more. */
export const PreviewLong: Story = {
  name: "Preview, long",
  args: {
    document: goodnightDocument,
    variant: "preview",
    showHeading: false,
  },
  play: async ({ canvas, canvasElement }) => {
    await placed(canvasElement);
    // The preview starts over once names arrive, so query it fresh.
    await waitFor(() =>
      expect(
        canvas.getByText("Drag to see more, or open in canvas")
      ).toBeVisible()
    );
  },
};

export const OnAPhone: Story = {
  name: "On a phone",
  args: { document: porchDocument },
  globals: phone,
  play: async ({ canvasElement }) => {
    await placed(canvasElement);
    await expectNoHorizontalOverflow(canvasElement);
  },
};
