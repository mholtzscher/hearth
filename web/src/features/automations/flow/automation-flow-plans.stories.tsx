import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, waitFor, within } from "storybook/test";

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
        name: "Only if: Lamp power, is off",
      })
    ).toBeVisible();
    await expect(node(canvasElement, "#skip")).toHaveTextContent(
      "Skip automation"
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

/** Two starts lead to one routine. Heating paths name their conditions in order. */
export const Goodnight: Story = {
  args: { document: goodnightDocument },
  play: async ({ canvas, canvasElement }) => {
    await placed(canvasElement);
    await waitFor(() => expect(cards(canvasElement)).toBeGreaterThan(15));
    const bedside = await canvas.findByRole("article", {
      name: "When: Bedside button, sends “Single press”",
    });
    const nightly = canvas.getByRole("article", {
      name: /^When: it's 10:30\sPM every day$/u,
    });
    await expect(
      canvas.getAllByRole("article", { name: /^When:/u })
    ).toHaveLength(2);
    await waitFor(() =>
      expect(nightly.getBoundingClientRect().left).toBeLessThan(
        bedside.getBoundingClientRect().left
      )
    );
    await expect(
      canvas.getByRole("article", { name: "Choose: First matching path" })
    ).toBeVisible();
    const paths = [
      [/^Outdoor temperature is below 0\s°C$/u, "heat-high"],
      [/^Outdoor temperature is below 8\s°C$/u, "heat-mid"],
      [/^Otherwise$/u, "heat-low"],
    ] as const;
    const labels = canvasElement.querySelectorAll(
      '[data-slot="flow-choice-label"]'
    );
    await expect(Array.from(labels, (label) => label.textContent)).toEqual(
      paths.map(([name]) => expect.stringMatching(name))
    );
    await Promise.all(
      paths.map(async ([name, target], index) => {
        await expect(labels[index]).toBeVisible();
        await expect(canvas.getByRole("group", { name })).toContainElement(
          node(canvasElement, target)
        );
      })
    );
    await expect(canvas.queryAllByText(/^Option \d+/iu)).toHaveLength(0);
    await waitFor(() => {
      const lanes = Array.from(
        canvasElement.querySelectorAll('[data-slot="flow-choice-label"]'),
        (label) => label.getBoundingClientRect()
      );
      for (const [index, [, target]] of paths.entries()) {
        const lane = lanes[index];
        const card = node(canvasElement, target).getBoundingClientRect();
        const offset =
          lane.left + lane.width / 2 - (card.left + card.width / 2);
        expect(Math.abs(offset)).toBeLessThan(1);
        expect(lane.bottom).toBeLessThanOrEqual(card.top);
        if (index > 0) {
          expect(lanes[index - 1].right).toBeLessThanOrEqual(lane.left);
        }
      }
    });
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
        name: "When: Only when started by hand or by another Automation",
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
    await expect(canvasElement.querySelector("[data-flow-insert]")).toBeNull();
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
        canvas.getByText("Drag to see more, or open in Automations")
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

export const ChoiceDetails: Story = {
  args: { document: goodnightDocument },
  play: async ({ canvas, canvasElement, userEvent: user }) => {
    await placed(canvasElement);
    await user.click(node(canvasElement, "heating"));
    const panel = within(
      await canvas.findByRole("region", { name: "Choose: First matching path" })
    );
    const choices = await panel.findAllByRole("listitem");
    await waitFor(() => {
      expect(choices).toHaveLength(3);
      expect(choices[0]).toHaveTextContent(
        /Outdoor temperature is below 0\s°C/u
      );
      expect(choices[1]).toHaveTextContent(
        /Outdoor temperature is below 8\s°C/u
      );
      expect(choices[2]).toHaveTextContent("Otherwise");
      expect(choices[0]).toHaveTextContent(
        /Set Thermostat to heat at 19\s°C and cool at 24\s°C/u
      );
    });
    const technical = panel.getByRole("button", { name: "Technical details" });
    await expect(technical).toHaveAttribute("aria-expanded", "false");
    await user.click(technical);
    await expect(await panel.findByText(/"operand": 8000/u)).toBeVisible();
    await user.click(technical);
  },
};

export const WaitDetails: Story = {
  globals: phone,
  play: async ({ canvasElement, userEvent: user }) => {
    await placed(canvasElement);
    await user.click(node(canvasElement, "settle"));
    const sheet = within(
      await within(canvasElement.ownerDocument.body).findByRole("dialog")
    );
    await expect(
      sheet.getByRole("heading", { name: "10 minutes" })
    ).toBeVisible();
    await expect(
      sheet.queryByRole("button", { name: "Technical details" })
    ).toBeNull();
    await expectNoHorizontalOverflow(canvasElement);
  },
};
