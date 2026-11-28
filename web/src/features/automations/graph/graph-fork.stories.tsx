import type { Decorator, Meta, StoryObj } from "@storybook/react-vite";
import { expect } from "storybook/test";

import { GraphFork } from "./graph-fork";
import { GraphNode } from "./graph-node";
import { GraphSequence } from "./graph-sequence";

const isShown = (element: Element | null) =>
  element !== null && getComputedStyle(element).display !== "none";
const box = (element: Element | null | undefined) => {
  if (!element) {
    throw new Error("Missing element");
  }
  return element.getBoundingClientRect();
};
const sideBoxes = (canvasElement: HTMLElement) =>
  [...canvasElement.querySelectorAll('[data-slot="graph-fork-side"]')].map(box);

const wide: Decorator = (Story) => (
  <div className="w-[1200px]">
    <Story />
  </div>
);

const meta = {
  title: "Components/Automations/Graph/Parts/Fork",
  component: GraphFork,
  tags: ["ai-generated"],
  decorators: [
    (Story) => (
      <div className="p-6">
        <Story />
      </div>
    ),
  ],
  args: {
    label: "Check",
    check: "Illuminance (Porch sensor) is below 10 lx",
    nodeId: "dark",
    sides: [
      {
        id: "dark/then",
        label: "Yes",
        items: [
          {
            id: "porch-on",
            content: (
              <GraphNode kind="action" label="Action" nodeId="porch-on">
                Turn on Porch light (Porch switch)
              </GraphNode>
            ),
          },
          {
            id: "hold",
            content: (
              <GraphNode kind="wait" label="Wait" nodeId="hold">
                Wait 2 minutes
              </GraphNode>
            ),
          },
        ],
      },
      {
        id: "dark/else",
        label: "No",
        items: [
          {
            id: "porch-off",
            content: (
              <GraphNode kind="action" label="Action" nodeId="porch-off">
                Turn off Porch light (Porch switch)
              </GraphNode>
            ),
          },
        ],
      },
    ],
  },
} satisfies Meta<typeof GraphFork>;
export default meta;
type Story = StoryObj<typeof meta>;

/** With room for both, the sides sit side by side and rejoin below. */
export const SideBySide: Story = {
  play: async ({ canvas, canvasElement }) => {
    await expect(
      canvas.getByRole("list", { name: /Illuminance/u })
    ).toBeVisible();
    await expect(
      isShown(canvasElement.querySelector('[data-slot="graph-fork-rail"]'))
    ).toBe(false);
  },
};

/** In a wide container a two-way fork stays about two nodes wide, centred on its check. */
export const TwoWayOnWideContainer: Story = {
  decorators: [wide],
  play: async ({ canvasElement }) => {
    const [yes, no] = sideBoxes(canvasElement);
    const check = box(canvasElement.querySelector('[data-slot="graph-node"]'));
    await expect(no.right - yes.left).toBeLessThanOrEqual(680);
    await expect(
      Math.abs((yes.left + no.right) / 2 - (check.left + check.right) / 2)
    ).toBeLessThanOrEqual(1);
  },
};

/** Narrower than two 240px columns, the sides stack under one rail. */
export const StackedInNarrowContainer: Story = {
  decorators: [
    (Story) => (
      <div className="w-[360px]">
        <Story />
      </div>
    ),
  ],
  play: async ({ canvas, canvasElement }) => {
    await expect(
      isShown(canvasElement.querySelector('[data-slot="graph-fork-rail"]'))
    ).toBe(true);
    await expect(canvas.getByText("No")).toBeVisible();
  },
};

/** An If without Else: the empty side is a bypass beside the filled side, which stays on the line. */
export const EmptySideBypass: Story = {
  decorators: [wide],
  args: {
    sides: [
      {
        id: "dark/then",
        label: "Yes",
        items: [
          {
            id: "porch-on",
            content: (
              <GraphNode kind="action" label="Action" nodeId="porch-on">
                Turn on Porch light (Porch switch)
              </GraphNode>
            ),
          },
        ],
      },
      { id: "dark/else", label: "No: carry on", items: [] },
    ],
  },
  play: async ({ canvas, canvasElement }) => {
    await expect(canvas.getAllByRole("article")).toHaveLength(2);
    await expect(canvas.getByText("No: carry on")).toBeVisible();
    const [check, filled] = [
      ...canvasElement.querySelectorAll('[data-slot="graph-node"]'),
    ].map(box);
    await expect(
      Math.abs(
        (filled.left + filled.right) / 2 - (check.left + check.right) / 2
      )
    ).toBeLessThanOrEqual(1);
    const bypass = box(canvasElement.querySelector("[data-bypass]"));
    await expect(bypass.width).toBeLessThan(200);
  },
};

/** Choose: one side per branch in order, then Otherwise, close together on a wide container. */
export const ThreeWayOnWideContainer: Story = {
  decorators: [wide],
  args: {
    label: "Check",
    check: "Do the first of these that applies",
    nodeId: "heating",
    sides: [
      {
        id: "heating/branch/freezing",
        label: "If Outdoor temperature (Weather station) is below 0 °C",
        items: [
          {
            id: "heat-high",
            content: (
              <GraphNode kind="action" label="Action" nodeId="heat-high">
                Set Thermostat (Hallway) to heat at 19 °C and cool at 24 °C
              </GraphNode>
            ),
          },
        ],
      },
      {
        id: "heating/branch/cold",
        label: "If Outdoor temperature (Weather station) is below 8 °C",
        items: [
          {
            id: "heat-mid",
            content: (
              <GraphNode kind="action" label="Action" nodeId="heat-mid">
                Set Thermostat (Hallway) to heat at 18 °C and cool at 24 °C
              </GraphNode>
            ),
          },
        ],
      },
      {
        id: "heating/default",
        label: "Otherwise",
        items: [
          {
            id: "heat-low",
            content: (
              <GraphNode kind="action" label="Action" nodeId="heat-low">
                Set Thermostat (Hallway) to heat at 17 °C and cool at 24 °C
              </GraphNode>
            ),
          },
        ],
      },
    ],
  },
  play: async ({ canvasElement }) => {
    const sides = sideBoxes(canvasElement);
    await expect(sides).toHaveLength(3);
    await expect(sides[2].right - sides[0].left).toBeLessThanOrEqual(1020);
  },
};

/** The admission check: Yes carries on at the normal spacing, No ends in a labelled stub. */
export const AdmissionGate: Story = {
  args: {
    label: "Only if",
    check: "Away mode (House) is off",
    nodeId: "#admission",
    sides: [
      { id: "#admission/pass", label: "Yes", items: [] },
      {
        id: "#admission/skip",
        label: "No: nothing happens",
        rejoins: false,
        items: [],
        endNodeId: "#skip",
      },
    ],
  },
  render: (args) => (
    <GraphSequence
      items={[
        { id: "#admission", content: <GraphFork {...args} /> },
        {
          id: "lock",
          content: (
            <GraphNode kind="action" label="Action" nodeId="lock">
              Lock Front door (Front door lock)
            </GraphNode>
          ),
        },
      ]}
    />
  ),
  play: async ({ canvas, canvasElement }) => {
    await expect(canvas.getByText("No: nothing happens")).toBeVisible();
    await expect(
      canvasElement.querySelector('[data-node-id="#skip"]')
    ).toHaveAttribute("data-rejoins", "false");
    const [check, next] = canvas.getAllByRole("article").map(box);
    await expect(next.top - check.bottom).toBe(24);
  },
};

/** A fork inside a side: the inner one stacks before the outer one. */
export const Nested: Story = {
  args: {
    label: "Check",
    check: "Guest mode (House) is on",
    nodeId: "guest-mode",
    sides: [
      {
        id: "guest-mode/then",
        label: "Yes",
        items: [
          {
            id: "hallway-dim",
            content: (
              <GraphNode kind="action" label="Action" nodeId="hallway-dim">
                Set Hallway brightness (Hallway dimmer) to 10 %
              </GraphNode>
            ),
          },
        ],
      },
      {
        id: "guest-mode/else",
        label: "No",
        items: [
          {
            id: "hallway-off",
            content: (
              <GraphNode kind="action" label="Action" nodeId="hallway-off">
                Turn off Hallway light (Hallway dimmer)
              </GraphNode>
            ),
          },
          {
            id: "porch-on",
            content: (
              <GraphFork
                label="Check"
                check="Porch light (Porch switch) is on"
                nodeId="porch-on"
                sides={[
                  {
                    id: "porch-on/then",
                    label: "Yes",
                    items: [
                      {
                        id: "porch-routine",
                        content: (
                          <GraphNode
                            kind="automation"
                            label="Runs another Automation"
                            nodeId="porch-routine"
                          >
                            Run Porch light off
                          </GraphNode>
                        ),
                      },
                    ],
                  },
                  { id: "porch-on/else", label: "No: carry on", items: [] },
                ]}
              />
            ),
          },
        ],
      },
    ],
  },
  decorators: [
    (Story) => (
      <div className="w-[720px]">
        <Story />
      </div>
    ),
  ],
  play: async ({ canvasElement }) => {
    const rails = canvasElement.querySelectorAll(
      '[data-slot="graph-fork-rail"]'
    );
    await expect([...rails].map(isShown)).toStrictEqual([false, true]);
  },
};
