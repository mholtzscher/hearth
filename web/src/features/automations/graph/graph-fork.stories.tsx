import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect } from "storybook/test";

import { GraphFork } from "./graph-fork";
import { GraphNode } from "./graph-node";

const isShown = (element: Element | null) =>
  element !== null && getComputedStyle(element).display !== "none";

const meta = {
  title: "Components/GraphFork",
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
    check: "If Illuminance (Porch sensor) is below 10",
    nodeId: "dark",
    sides: [
      {
        id: "dark/then",
        label: "Then · true",
        items: [
          {
            id: "porch-on",
            content: (
              <GraphNode kind="action" label="Command" nodeId="porch-on">
                set Porch light (Porch switch) · parameters {'{"value":true}'}
              </GraphNode>
            ),
          },
          {
            id: "hold",
            content: (
              <GraphNode kind="wait" label="Delay" nodeId="hold">
                Wait 2 minutes
              </GraphNode>
            ),
          },
        ],
      },
      {
        id: "dark/else",
        label: "Else · false",
        items: [
          {
            id: "porch-off",
            content: (
              <GraphNode kind="action" label="Command" nodeId="porch-off">
                set Porch light (Porch switch) · parameters {'{"value":false}'}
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
      canvas.getByRole("list", { name: /If Illuminance/u })
    ).toBeVisible();
    await expect(
      isShown(canvasElement.querySelector('[data-slot="graph-fork-rail"]'))
    ).toBe(false);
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
    await expect(canvas.getByText("Else · false")).toBeVisible();
  },
};

/** An If without Else: the empty side is its label and a line, not a box. */
export const EmptySide: Story = {
  args: {
    sides: [
      {
        id: "dark/then",
        label: "Then · true",
        items: [
          {
            id: "porch-on",
            content: (
              <GraphNode kind="action" label="Command" nodeId="porch-on">
                set Porch light (Porch switch) · parameters {'{"value":true}'}
              </GraphNode>
            ),
          },
        ],
      },
      { id: "dark/else", label: "No Else; continue when false.", items: [] },
    ],
  },
  play: async ({ canvas }) => {
    await expect(canvas.getAllByRole("article")).toHaveLength(2);
    await expect(
      canvas.getByText("No Else; continue when false.")
    ).toBeVisible();
  },
};

/** Choose: one side per branch in order, then the default. */
export const ThreeWayChoose: Story = {
  args: {
    label: "Check",
    check: "Choose the first matching path",
    nodeId: "heating",
    sides: [
      {
        id: "heating/branch/freezing",
        label:
          "Path 1 · Outdoor temperature (Weather station) value is below 0",
        items: [
          {
            id: "heat-high",
            content: (
              <GraphNode kind="action" label="Command" nodeId="heat-high">
                set_range Thermostat (Hallway) · parameters{" "}
                {'{"low":19,"high":24}'}
              </GraphNode>
            ),
          },
        ],
      },
      {
        id: "heating/branch/cold",
        label:
          "Path 2 · Outdoor temperature (Weather station) value is below 8",
        items: [
          {
            id: "heat-mid",
            content: (
              <GraphNode kind="action" label="Command" nodeId="heat-mid">
                set_range Thermostat (Hallway) · parameters{" "}
                {'{"low":18,"high":24}'}
              </GraphNode>
            ),
          },
        ],
      },
      {
        id: "heating/default",
        label: "Default",
        items: [
          {
            id: "heat-low",
            content: (
              <GraphNode kind="action" label="Command" nodeId="heat-low">
                set_range Thermostat (Hallway) · parameters{" "}
                {'{"low":17,"high":24}'}
              </GraphNode>
            ),
          },
        ],
      },
    ],
  },
  play: async ({ canvasElement }) => {
    await expect(
      canvasElement.querySelectorAll('[data-slot="graph-fork-side"]')
    ).toHaveLength(3);
  },
};

/** The admission check: passing carries on down the line, the other side stops. */
export const AdmissionGate: Story = {
  args: {
    label: "Only if",
    check: "Away mode (House) value equals false",
    nodeId: "#admission",
    sides: [
      { id: "#admission/pass", label: "True", items: [] },
      {
        id: "#admission/skip",
        label: "False or unknown",
        rejoins: false,
        items: [
          {
            id: "#skip",
            content: (
              <GraphNode kind="stop" label="Skip" nodeId="#skip">
                No Run starts.
              </GraphNode>
            ),
          },
        ],
      },
    ],
  },
  play: async ({ canvasElement }) => {
    await expect(
      canvasElement.querySelector('[data-side-id="#admission/skip"]')
    ).toHaveAttribute("data-rejoins", "false");
  },
};

/** A fork inside a side: the inner one stacks before the outer one. */
export const Nested: Story = {
  args: {
    label: "Check",
    check: "If Guest mode (House) value equals true",
    nodeId: "guest-mode",
    sides: [
      {
        id: "guest-mode/then",
        label: "Then · true",
        items: [
          {
            id: "hallway-dim",
            content: (
              <GraphNode kind="action" label="Command" nodeId="hallway-dim">
                set Hallway brightness (Hallway dimmer) · parameters{" "}
                {'{"value":10}'}
              </GraphNode>
            ),
          },
        ],
      },
      {
        id: "guest-mode/else",
        label: "Else · false",
        items: [
          {
            id: "hallway-off",
            content: (
              <GraphNode kind="action" label="Command" nodeId="hallway-off">
                set Hallway light (Hallway dimmer) · parameters{" "}
                {'{"value":false}'}
              </GraphNode>
            ),
          },
          {
            id: "porch-on",
            content: (
              <GraphFork
                label="Check"
                check="If Porch light (Porch switch) value equals true"
                nodeId="porch-on"
                sides={[
                  {
                    id: "porch-on/then",
                    label: "Then · true",
                    items: [
                      {
                        id: "porch-routine",
                        content: (
                          <GraphNode
                            kind="automation"
                            label="Sub automation"
                            nodeId="porch-routine"
                          >
                            Run Porch light off
                          </GraphNode>
                        ),
                      },
                    ],
                  },
                  {
                    id: "porch-on/else",
                    label: "No Else; continue when false.",
                    items: [],
                  },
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
