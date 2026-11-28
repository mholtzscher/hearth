import type { Meta } from "@storybook/react-vite";
import { expect, userEvent, waitFor, within } from "storybook/test";

import { automationGraphHandlers } from "../../../../.storybook/automation-graph-fixtures";
import type { AutomationGraph } from "./automation-graph";

/**
 * The shared setup and play helpers for the `Components/Automations/Graph`
 * stories. Each story file names these members and keeps `title`, `component`,
 * and `tags` literal: the indexer and the manifest's snippet extractor read
 * those statically and cannot resolve a spread of this object.
 */
export const graphMeta = {
  decorators: [
    (Story) => (
      <div className="max-tablet:px-5 px-7 py-6">
        <Story />
      </div>
    ),
  ],
  beforeEach: ({ msw }) => {
    msw.use(...automationGraphHandlers());
  },
} satisfies Omit<Meta<typeof AutomationGraph>, "title" | "component" | "tags">;

export const phone = { viewport: { value: "phone", isRotated: false } };
export const smallPhone = {
  viewport: { value: "smallPhone", isRotated: false },
};

// What the plays read: nodes, forks, their sides and the colour of the path.

export const nodes = (canvasElement: HTMLElement) =>
  [
    ...canvasElement.querySelectorAll<HTMLElement>('[data-slot="graph-node"]'),
  ].map((node) => node.dataset.kind);
export const forkOf = (canvasElement: HTMLElement, id: string) => {
  const found = canvasElement.querySelector<HTMLElement>(
    `[data-slot="graph-fork"][data-fork-id="${id}"]`
  );
  if (!found) {
    throw new Error(`No fork ${id}`);
  }
  return found;
};
/** A fork's own sides, not those of forks nested inside them. */
export const sidesOf = (fork: HTMLElement) =>
  [
    ...fork.querySelectorAll<HTMLElement>('[data-slot="graph-fork-side"]'),
  ].filter((side) => side.closest('[data-slot="graph-fork"]') === fork);
export const sideLabels = (fork: HTMLElement) =>
  sidesOf(fork).map((side) =>
    // The Only if's sides are their own labels.
    (
      side.querySelector('[data-slot="graph-fork-side-label"]') ?? side
    ).textContent?.replace(/^(?:Taken|Not taken): /u, "")
  );
export const sideById = (canvasElement: HTMLElement, id: string) => {
  const found = canvasElement.querySelector<HTMLElement>(
    `[data-slot="graph-fork-side"][data-side-id="${id}"]`
  );
  if (!found) {
    throw new Error(`No side ${id}`);
  }
  return found;
};
/** Waits for Entity names, so the play reads the plain wording, not ids. */
export const wordsReady = (canvasElement: HTMLElement) =>
  waitFor(() => {
    expect(
      canvasElement.querySelector('[data-slot="graph-node"] a')
    ).not.toBeNull();
    expect(canvasElement.textContent).not.toMatch(/ent_0/u);
  });
export const startText = (canvasElement: HTMLElement) =>
  canvasElement.querySelector(
    '[data-node-id="#start"] [data-slot="graph-node-text"]'
  )?.textContent;

/** The path's orange, read from a connector the Run took. */
export const pathColor = (canvasElement: HTMLElement) => {
  const taken = canvasElement.querySelector(
    '[data-slot="graph-sequence-item"][data-taken="taken"]:not(:first-child)'
  );
  if (!taken) {
    throw new Error("No taken connector");
  }
  return getComputedStyle(taken, "::before").backgroundColor;
};
/** Waits until a drawn Run's path is on the graph, which follows its first paint. */
export const pathDrawn = (canvasElement: HTMLElement) =>
  waitFor(() => {
    pathColor(canvasElement);
  });
/** The colour of a side's line back down to the rejoin, or its drop when it has Steps. */
export const sideLine = (side: HTMLElement) => {
  // Only this side's own pieces, never those of a fork nested inside it.
  const piece =
    side.querySelector(
      ':scope > [data-slot="graph-fork-tail"], :scope > div > [data-slot="graph-fork-tail"]'
    ) ?? side.querySelector(':scope > [data-slot="graph-fork-split"]');
  return piece ? getComputedStyle(piece).backgroundColor : "";
};
/**
 * Pins one way through a fork: which side the Run took, that it is drawn as
 * the path, and that every other side is not.
 */
export const expectTaken = async (
  canvasElement: HTMLElement,
  forkId: string,
  takenId: string
) => {
  await waitFor(() =>
    expect(
      canvasElement.querySelector('[data-slot="automation-graph-summary"]')
    ).not.toBeNull()
  );
  const orange = pathColor(canvasElement);
  const sides = sidesOf(forkOf(canvasElement, forkId));
  await expect(
    sides.map((side) => [
      side.dataset.sideId,
      side.dataset.taken,
      sideLine(side) === orange,
    ])
  ).toStrictEqual(
    sides.map((side) => {
      const taken = side.dataset.sideId === takenId;
      return [side.dataset.sideId, taken ? "taken" : "not-taken", taken];
    })
  );
};

// Runs: cards, their lines and their details.

export const summary = (canvasElement: HTMLElement) =>
  canvasElement.querySelector('[data-slot="automation-graph-summary"]')
    ?.textContent;
export const node = (canvasElement: HTMLElement, id: string) => {
  const found = canvasElement.querySelector<HTMLElement>(
    `[data-slot="graph-node"][data-node-id="${id}"]`
  );
  if (!found) {
    throw new Error(`No node ${id}`);
  }
  return found;
};
/** The one line a Run added to a card, or undefined when it added none. */
export const cardLine = (canvasElement: HTMLElement, id: string) =>
  node(canvasElement, id)
    .querySelector('[data-slot="graph-node-status"]')
    ?.textContent?.replaceAll(" ", " ");
/** Waits until a node's card line reads `text`. */
export const findLine = (
  canvasElement: HTMLElement,
  id: string,
  text: string
) => waitFor(() => expect(cardLine(canvasElement, id)).toBe(text));
/** An element's height with its vertical margins. */
export const block = (element: Element) => {
  const style = getComputedStyle(element);
  return (
    element.getBoundingClientRect().height +
    Number(style.marginTop.replace("px", "")) +
    Number(style.marginBottom.replace("px", ""))
  );
};
/** Opens a node's details and returns the surface it opened. */
export const openDetails = async (canvasElement: HTMLElement, name: string) => {
  const body = within(canvasElement.ownerDocument.body);
  const [target] = await within(canvasElement).findAllByRole("button", {
    name: `Details: ${name}`,
  });
  if (!target) {
    throw new Error(`No details for ${name}`);
  }
  await userEvent.click(target);
  return within(await body.findByRole("dialog"));
};

// Summary: folded checks and their controls.

export const graphOf = (canvasElement: HTMLElement) => {
  const found = canvasElement.querySelector<HTMLElement>(
    '[data-slot="automation-graph"]'
  );
  if (!found) {
    throw new Error("No graph");
  }
  return found;
};
export const foldControl = (canvasElement: HTMLElement, id: string) =>
  canvasElement.querySelector<HTMLElement>(`[data-fold-control="${id}"]`);
/** Presses a fold control and waits for it to redraw as the other word. */
export const pressFold = async (
  canvasElement: HTMLElement,
  id: string,
  next: "Expand" | "Collapse"
) => {
  const control = foldControl(canvasElement, id);
  if (!control) {
    throw new Error(`No fold control for ${id}`);
  }
  await userEvent.click(control);
  await waitFor(() => expect(foldControl(canvasElement, id)).toHaveFocus());
  await expect(foldControl(canvasElement, id)).toHaveTextContent(next);
};
export const forkIds = (canvasElement: HTMLElement) =>
  [
    ...canvasElement.querySelectorAll<HTMLElement>('[data-slot="graph-fork"]'),
  ].map((fork) => fork.dataset.forkId);
export const stackedRails = (canvasElement: HTMLElement) =>
  [...canvasElement.querySelectorAll('[data-slot="graph-fork-rail"]')].filter(
    (rail) => getComputedStyle(rail).display !== "none"
  ).length;

// Lanes: a one-sided check keeping its real fork in a narrow column.

const centre = (element: Element) => {
  const { left, right } = element.getBoundingClientRect();
  return (left + right) / 2;
};
const overlaps = (a: DOMRect, b: DOMRect) =>
  a.left < b.right && b.left < a.right && a.top < b.bottom && b.top < a.bottom;
const cardsIn = (element: Element) => [
  ...element.querySelectorAll<HTMLElement>('[data-slot="graph-node"]'),
];
/** A fork's own piece, not one of a fork nested inside it. */
const ownPiece = (fork: HTMLElement, slot: string) =>
  fork.querySelector<HTMLElement>(
    `:scope > [data-slot="graph-fork-frame"] > [data-slot="graph-fork-body"] > [data-slot="${slot}"]`
  );
/** The card after a fork on the line, past the end of any check it closes. */
const cardAfter = (fork: HTMLElement): Element | null | undefined => {
  const item = fork.closest('[data-slot="graph-sequence-item"]');
  const next = item?.nextElementSibling;
  if (next) {
    return next.querySelector('[data-slot="graph-node"]');
  }
  const outer = item?.parentElement?.closest<HTMLElement>(
    '[data-slot="graph-fork"]'
  );
  return outer && cardAfter(outer);
};
/** A one-sided fork's side with Steps, its empty side and that side's lane. */
const laneParts = (canvasElement: HTMLElement, forkId: string) => {
  const fork = forkOf(canvasElement, forkId);
  const [filled, empty] = sidesOf(fork);
  const lane = empty?.querySelector<HTMLElement>(
    ':scope > [data-slot="graph-fork-lane"]'
  );
  if (!(filled && empty && lane)) {
    throw new Error(`Fork ${forkId} has no lane`);
  }
  return { fork, filled, empty, lane };
};

/**
 * Pins a one-sided check drawn with a lane: the check, each card of its Steps
 * and the card after it share one center, so the main line is straight; the
 * fork has not stacked; its lane runs right of its cards; and the empty side's
 * label covers no card.
 */
export const expectLaneFork = async (
  canvasElement: HTMLElement,
  forkId: string
) => {
  await wordsReady(canvasElement);
  await canvasElement.ownerDocument.fonts.ready;
  const { fork, filled, empty, lane } = laneParts(canvasElement, forkId);
  const check = fork.querySelector(':scope > [data-slot="graph-node"]');
  const after = cardAfter(fork);
  if (!(check && after)) {
    throw new Error(`Fork ${forkId} has no check or no card after it`);
  }
  const line = [check, ...cardsIn(filled), after];
  const at = centre(check);
  await expect(
    line.map((card) => Math.abs(centre(card) - at) < 0.5)
  ).toStrictEqual(line.map(() => true));
  const rail = ownPiece(fork, "graph-fork-rail");
  await expect(rail && getComputedStyle(rail).display).toBe("none");
  await expect(getComputedStyle(lane).display).toBe("block");
  const laneAt = lane.getBoundingClientRect().right;
  await expect(
    cardsIn(filled).every((card) => card.getBoundingClientRect().right < laneAt)
  ).toBe(true);
  const label = empty.querySelector('[data-slot="graph-fork-side-label"]');
  if (!label) {
    throw new Error(`Fork ${forkId} has no label on its empty side`);
  }
  const labelBox = label.getBoundingClientRect();
  await expect(
    cardsIn(canvasElement).filter((card) =>
      overlaps(card.getBoundingClientRect(), labelBox)
    )
  ).toHaveLength(0);
};

/**
 * Which of a lane fork's lines a Run drew as the path: the line into its
 * Steps, the line back out of them, and the lane around them.
 */
export const laneTaken = (canvasElement: HTMLElement, forkId: string) => {
  const { filled, lane } = laneParts(canvasElement, forkId);
  const orange = pathColor(canvasElement);
  const label = filled.querySelector(
    ':scope > [data-slot="graph-fork-side-label"]'
  );
  const back = filled.querySelector(
    ':scope > div > [data-slot="graph-fork-tail"]'
  );
  if (!(label && back)) {
    throw new Error("No line into or out of the Steps");
  }
  return {
    into: getComputedStyle(label, "::after").backgroundColor === orange,
    back: getComputedStyle(back).backgroundColor === orange,
    lane: getComputedStyle(lane).borderRightColor === orange,
  };
};
