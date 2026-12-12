import type { Meta } from "@storybook/react-vite";
import { expect, waitFor } from "storybook/test";

import {
  automationGraphHandlers,
  graphHousehold,
} from "../../../../.storybook/automation-graph-fixtures";
import type { AutomationFlow } from "./automation-flow";

/**
 * Shared setup for the `Components/Automations/Flow` stories. Each story file
 * keeps `title`, `component` and `tags` literal, because the indexer reads
 * them statically.
 */
export const flowMeta = {
  parameters: graphHousehold,
  decorators: [
    (Story, { args }) => (
      <div
        className={
          args.variant === "preview"
            ? "max-tablet:px-3 max-w-[720px] px-6 py-6"
            : "max-tablet:p-3 h-[760px] p-6"
        }
      >
        <Story />
      </div>
    ),
  ],
  beforeEach: ({ msw }) => {
    msw.use(...automationGraphHandlers());
  },
} satisfies Omit<Meta<typeof AutomationFlow>, "title" | "component" | "tags">;

export const phone = { viewport: { value: "phone", isRotated: false } };

/** A card or terminal by its flow node id. */
export const node = (canvasElement: HTMLElement, id: string) => {
  const found = canvasElement.querySelector<HTMLElement>(
    `[data-node-id="${CSS.escape(id)}"]`
  );
  if (!found) {
    throw new Error(`No node ${id}`);
  }
  return found;
};

export const cards = (canvasElement: HTMLElement) =>
  canvasElement.querySelectorAll('[data-slot="flow-node"]').length;

/** The one line a Run added to a card, or undefined when it added none. */
export const cardLine = (canvasElement: HTMLElement, id: string) =>
  node(canvasElement, id)
    .querySelector('[data-slot="flow-run-line"]')
    ?.textContent?.replaceAll(" ", " ");

/** Waits until a card's Run line reads `text`. */
export const findLine = (
  canvasElement: HTMLElement,
  id: string,
  text: string
) => waitFor(() => expect(cardLine(canvasElement, id)).toBe(text));

export const summary = (canvasElement: HTMLElement) =>
  canvasElement
    .querySelector('[data-slot="flow-run-summary"]')
    ?.textContent?.replaceAll(" ", " ");

/** How a Run drew the line between two nodes: taken, not-taken, or unknown. */
export const lineInto = (
  canvasElement: HTMLElement,
  source: string,
  target: string
) =>
  canvasElement.querySelector<SVGElement>(
    `.react-flow__edge[data-id="${CSS.escape(`${source}->${target}`)}"] path[data-run]`
  )?.dataset.run;

/** Waits until the canvas has measured and placed its cards. */
export const placed = (canvasElement: HTMLElement) =>
  waitFor(() => {
    const viewport = canvasElement.querySelector<HTMLElement>(
      ".react-flow__viewport"
    );
    expect(viewport?.style.transform).toMatch(/scale/u);
    expect(cards(canvasElement)).toBeGreaterThan(0);
  });
