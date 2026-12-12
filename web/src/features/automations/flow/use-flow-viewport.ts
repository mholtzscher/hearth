import { useReactFlow } from "@xyflow/react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { RefObject } from "react";

import { prefersReducedMotion } from "../../../lib/motion";
import { layoutFlow } from "./flow-layout";
import type { Size } from "./flow-layout";
import type { FlowModel } from "./flow-model";

/** The tallest a preview grows; a taller plan fades out and pans by dragging. */
export const previewMaxHeight = 480;
/** Room the floating panel takes beside a card: its width plus its gap. */
const panelRoom = 420;
/** The floating panel's tallest, as `FlowPanelHost` caps it: min(640px, 70vh). */
const panelMaxHeight = () => Math.min(640, window.innerHeight * 0.7);
/** Room above the first card: the toolbar in a panel, a margin in a preview. */
const topRoom = { panel: 64, preview: 16 } as const;

const focusMargin = 8;
const focusShift = (start: number, end: number, low: number, high: number) => {
  // A card can be wider than a zoomed phone canvas. Show as much as fits.
  if (end - start + 2 * focusMargin > high - low) {
    return (low + high - start - end) / 2;
  }
  return Math.max(
    low + focusMargin - start,
    Math.min(0, high - focusMargin - end)
  );
};

const sameSize = (a: Size | undefined, b: Size) =>
  a !== undefined && a.width === b.width && a.height === b.height;

export interface Box {
  x: number;
  y: number;
  width: number;
  height: number;
}

/**
 * Card sizes as the browser measures them, the layout they produce, and where
 * the viewport sits. The plan opens like a document: its top, centred, at a
 * readable zoom. A preview sizes itself to the plan, up to `previewMaxHeight`.
 */
export const useFlowViewport = (
  model: FlowModel,
  canvas: RefObject<HTMLDivElement | null>,
  preview: boolean
) => {
  const flow = useReactFlow();
  const [measured, setMeasured] = useState<ReadonlyMap<string, Size>>(
    () => new Map()
  );
  const [width, setWidth] = useState(0);
  useEffect(() => {
    const element = canvas.current;
    if (!element || typeof ResizeObserver === "undefined") {
      return;
    }
    const observer = new ResizeObserver(([entry]) => {
      if (entry) {
        setWidth(entry.contentRect.width);
      }
    });
    observer.observe(element);
    return () => observer.disconnect();
  }, [canvas]);
  const positions = useMemo(
    () => layoutFlow(model, measured),
    [model, measured]
  );
  const box = useCallback(
    (id: string): Box => ({
      ...(positions.get(id) ?? { x: 0, y: 0 }),
      ...(measured.get(id) ?? { width: 0, height: 0 }),
    }),
    [positions, measured]
  );

  const measure = useCallback(
    (changes: Iterable<{ id: string; size: Size }>) =>
      setMeasured((current) => {
        const next = new Map(current);
        let changed = false;
        for (const { id, size } of changes) {
          const rounded = {
            width: Math.round(size.width),
            height: Math.round(size.height),
          };
          if (!sameSize(current.get(id), rounded)) {
            next.set(id, rounded);
            changed = true;
          }
        }
        return changed ? next : current;
      }),
    []
  );

  // Where the plan first sits, once every card is measured and the width known.
  const opening = useMemo(() => {
    if (!width || measured.size < model.nodes.length) {
      return;
    }
    const ids = [...positions.keys()];
    const boxes = ids.map((id) => box(id));
    const left = Math.min(...boxes.map((card) => card.x));
    const right = Math.max(...boxes.map((card) => card.x + card.width));
    const top = Math.min(...boxes.map((card) => card.y));
    const bottom = Math.max(...boxes.map((card) => card.y + card.height));
    const fit = (width - (preview ? 32 : 96)) / (right - left);
    const widestCard = Math.max(...boxes.map((card) => card.width));
    const cardFit = (width - 2 * focusMargin) / widestCard;
    const zoom = preview
      ? Math.max(0.5, Math.min(0.85, fit))
      : Math.min(cardFit, Math.max(0.55, Math.min(1, fit)));
    const offset = topRoom[preview ? "preview" : "panel"];
    const full = (bottom - top) * zoom + 2 * offset;
    return {
      viewport: {
        x: width / 2 - ((left + right) / 2) * zoom,
        y: offset - top * zoom,
        zoom,
      },
      height: Math.min(previewMaxHeight, full),
      cut: full > previewMaxHeight,
    };
  }, [width, measured, model.nodes.length, positions, box, preview]);
  const placed = useRef(false);
  useEffect(() => {
    if (opening && !placed.current) {
      placed.current = true;
      void flow.setViewport(opening.viewport);
    }
  }, [opening, flow]);

  // One focus pan for both cards and insertion points. React Flow's built-in
  // pan accepts partly visible cards and doesn't account for floating controls.
  const focusFrame = useRef(0);
  useEffect(() => {
    const element = canvas.current;
    if (!element || preview) {
      return;
    }
    const panTo = (target: HTMLElement) => {
      if (!target.matches(":focus-visible")) {
        return;
      }
      const frame = element.getBoundingClientRect();
      const item = target.getBoundingClientRect();
      const left = Math.max(0, frame.left);
      const right = Math.min(window.innerWidth, frame.right);
      const dx = focusShift(item.left, item.right, left, right);
      let top = Math.max(0, frame.top);
      let bottom = Math.min(window.innerHeight, frame.bottom);
      for (const panel of element.querySelectorAll(".react-flow__panel")) {
        const bounds = panel.getBoundingClientRect();
        if (
          bounds.right < item.left + dx - focusMargin ||
          bounds.left > item.right + dx + focusMargin
        ) {
          continue;
        }
        if (panel.classList.contains("top")) {
          top = Math.max(top, bounds.bottom);
        } else if (panel.classList.contains("bottom")) {
          bottom = Math.min(bottom, bounds.top);
        }
      }
      const dy = focusShift(item.top, item.bottom, top, bottom);
      if (dx || dy) {
        const { x, y, zoom } = flow.getViewport();
        void flow.setViewport({ x: x + dx, y: y + dy, zoom });
      }
    };
    const revealFocus = ({ target }: FocusEvent) => {
      if (
        target instanceof HTMLElement &&
        target.matches('.react-flow__node, [data-slot="flow-insert"]')
      ) {
        // Measure after React Flow resets the browser's native focus scroll.
        cancelAnimationFrame(focusFrame.current);
        focusFrame.current = requestAnimationFrame(() => panTo(target));
      }
    };
    element.addEventListener("focusin", revealFocus);
    return () => {
      element.removeEventListener("focusin", revealFocus);
      cancelAnimationFrame(focusFrame.current);
    };
  }, [canvas, flow, preview]);

  /** Pan just enough that a card, and the panel beside it, are on screen. */
  const bringIntoView = useCallback(
    (id: string, room = panelRoom) => {
      // Opening a card can follow focus in the same frame. The panel pan
      // already includes the card, so a later focus pan would interrupt it.
      cancelAnimationFrame(focusFrame.current);
      const frame = canvas.current?.getBoundingClientRect();
      const card = box(id);
      if (!frame || !card.width) {
        return;
      }
      const viewport = flow.getViewport();
      const topLeft = flow.flowToScreenPosition({ x: card.x, y: card.y });
      const bottomRight = flow.flowToScreenPosition({
        x: card.x + card.width,
        y: card.y + card.height,
      });
      let dx = 0;
      let dy = 0;
      if (bottomRight.x + room > frame.right - 16) {
        dx = frame.right - 16 - (bottomRight.x + room);
      }
      if (topLeft.x + dx < frame.left + 16) {
        dx = frame.left + 16 - topLeft.x;
      }
      // The panel hangs from the card's top edge, so leave room for all of it.
      const panel = Math.min(panelMaxHeight(), frame.height - 88);
      const bottom = Math.max(bottomRight.y + 120, topLeft.y + panel + 16);
      if (topLeft.y < frame.top + 72) {
        dy = frame.top + 72 - topLeft.y;
      } else if (bottom > frame.bottom) {
        dy = Math.max(frame.bottom - bottom, frame.top + 72 - topLeft.y);
      }
      if (dx || dy) {
        void flow.setViewport(
          { x: viewport.x + dx, y: viewport.y + dy, zoom: viewport.zoom },
          { duration: prefersReducedMotion() ? 0 : 240 }
        );
      }
    },
    [box, flow, canvas]
  );

  /** Centre a card, as Jump does. */
  const centre = useCallback(
    (id: string) => {
      const card = box(id);
      if (card.width) {
        void flow.setCenter(card.x + card.width / 2, card.y + card.height / 2, {
          zoom: flow.getZoom(),
          duration: prefersReducedMotion() ? 0 : 240,
        });
      }
    },
    [box, flow]
  );

  // A card asked to be revealed comes into view once it is measured and placed.
  const reveal = useRef<string | null>(null);
  const revealLater = useCallback((id: string) => {
    reveal.current = id;
  }, []);
  useEffect(() => {
    const id = reveal.current;
    if (!id || !measured.get(id) || !positions.get(id)) {
      return;
    }
    reveal.current = null;
    requestAnimationFrame(() => bringIntoView(id));
  }, [positions, measured, bringIntoView]);

  return {
    /** The canvas's own width, 0 until measured. */
    width,
    measured,
    positions,
    box,
    measure,
    bringIntoView,
    centre,
    revealLater,
    previewSize: opening
      ? { height: opening.height, cut: opening.cut }
      : { height: 240, cut: false },
  };
};
