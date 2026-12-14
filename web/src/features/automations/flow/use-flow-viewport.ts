import {
  useOnViewportChange,
  useReactFlow,
  useViewportStore,
} from "@xyflow/react";
import type { CoordinateExtent } from "@xyflow/react";
import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import type { RefObject } from "react";

import { prefersReducedMotion } from "../../../lib/motion";
import { layoutFlow } from "./flow-layout";
import type { Size } from "./flow-layout";
import type { FlowModel } from "./flow-model";

/** The tallest a preview grows; a taller plan fades out and pans by dragging. */
export const previewMaxHeight = 480;
/** Room the floating panel takes beside a card: its width plus its gap. */
export const panelRoom = 400;
/** Narrower canvases use a sheet, so they only need to fit the card. */
export const sheetBelow = 760;
/** Add Trigger keeps its touch size at any zoom, plus a gap and edge inset. */
export const triggerRoom = 164;
/** Room above the first card: the toolbar in a panel, a margin in a preview. */
const topRoom = { panel: 64, preview: 16 } as const;
// Clear the edit bar plus the 44px button and its gap above the When row.
const wrappedTriggerTop = 136;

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

// Keep the inspector clear of the edit bar, including its 20px gap.
const leftRoom = 212;
const rightLimit = (width: number) => width - panelRoom - 16;
const panelShift = (edge: number, width: number) =>
  Math.min(rightLimit(width), Math.max(leftRoom, edge)) - edge;

// React Flow bounds the visible world, not the translation. Convert the
// screen space reserved on either side of the card's right edge at this zoom.
export const usePanelExtent = (
  panel: { id: string } | undefined,
  { width, box }: { width: number; box: (id: string) => Box },
  floating: boolean
) => {
  const card = panel && floating ? box(panel.id) : undefined;
  const zoom = useViewportStore(({ transform }) => (card ? transform[2] : 1));
  const right = card && card.width > 0 ? card.x + card.width : undefined;
  const flow = useReactFlow();
  // translateExtent constrains gestures, but Fit View and focus moves can
  // set the transform directly. Finish those moves inside the same bounds.
  const constrain = useCallback(() => {
    if (right === undefined) {
      return;
    }
    const viewport = flow.getViewport();
    const dx = panelShift(viewport.x + right * viewport.zoom, width);
    if (Math.abs(dx) > 0.01) {
      void flow.setViewport({ ...viewport, x: viewport.x + dx });
    }
  }, [flow, right, width]);
  useOnViewportChange({ onEnd: constrain });

  // Let the opening pan finish. A later resize or reflow has no move event.
  const id = panel?.id;
  const active = useRef<string | undefined>(undefined);
  useLayoutEffect(() => {
    if (active.current === id) {
      constrain();
    }
    active.current = id;
  }, [constrain, id]);

  return useMemo<CoordinateExtent>(() => {
    if (right === undefined) {
      return [
        [-Infinity, -Infinity],
        [Infinity, Infinity],
      ];
    }
    return [
      [right - rightLimit(width) / zoom, -Infinity],
      [right + (width - leftRoom) / zoom, Infinity],
    ];
  }, [right, width, zoom]);
};

/**
 * Card sizes as the browser measures them, the layout they produce, and where
 * the viewport sits. The plan opens like a document: its top, centred, at a
 * readable zoom. A preview sizes itself to the plan, up to `previewMaxHeight`.
 */
export const useFlowViewport = (
  model: FlowModel,
  canvas: RefObject<HTMLDivElement | null>,
  preview: boolean,
  editable: boolean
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
    const center = width / 2 - ((left + right) / 2) * zoom;
    const wraps =
      editable &&
      model.nodes.some(({ id, data }) => {
        if (data.kind !== "start") {
          return false;
        }
        const start = box(id);
        return center + (start.x + start.width) * zoom + triggerRoom > width;
      });
    const offset = wraps
      ? wrappedTriggerTop
      : topRoom[preview ? "preview" : "panel"];
    const full = (bottom - top) * zoom + 2 * offset;
    return {
      viewport: {
        x: center,
        y: offset - top * zoom,
        zoom,
      },
      height: Math.min(previewMaxHeight, full),
      cut: full > previewMaxHeight,
    };
  }, [width, measured, model.nodes, positions, box, preview, editable]);
  const placed = useRef<boolean | null>(null);
  useEffect(() => {
    if (opening && (placed.current === null || (editable && !placed.current))) {
      placed.current = editable;
      void flow.setViewport(opening.viewport);
    }
  }, [opening, flow, editable]);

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
        target.matches(
          ".react-flow__node, [data-flow-insert], [data-flow-trigger]"
        )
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
    (id: string, center = false) => {
      // Opening a card can follow focus in the same frame. The panel pan
      // already includes the card, so a later focus pan would interrupt it.
      cancelAnimationFrame(focusFrame.current);
      const frame = canvas.current;
      const card = box(id);
      if (!frame || !card.width) {
        return;
      }
      const room = frame.clientWidth < sheetBelow ? 0 : panelRoom;
      const viewport = flow.getViewport();
      const zoom = Math.min(
        viewport.zoom,
        (frame.clientWidth - room - 32) / card.width
      );
      const left = viewport.x + card.x * zoom;
      const top = viewport.y + card.y * zoom;
      let dx = center
        ? (frame.clientWidth - room - card.width * zoom) / 2 - left
        : focusShift(
            left,
            left + card.width * zoom,
            8,
            frame.clientWidth - room - 8
          );
      if (room) {
        dx += panelShift(left + card.width * zoom + dx, frame.clientWidth);
      }
      // Only the When row starts at y=0. Opening its inspector can wrap Add Trigger.
      const above =
        editable && card.y === 0 ? wrappedTriggerTop : topRoom.panel;
      const dy = center
        ? (frame.clientHeight - card.height * zoom) / 2 - top
        : focusShift(
            top,
            top + card.height * zoom,
            above,
            frame.clientHeight - 112
          );
      if (dx || dy || zoom !== viewport.zoom) {
        void flow.setViewport(
          { x: viewport.x + dx, y: viewport.y + dy, zoom },
          { duration: prefersReducedMotion() ? 0 : 240 }
        );
      }
    },
    [box, flow, canvas, editable]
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
    revealLater,
    previewSize: opening
      ? { height: opening.height, cut: opening.cut }
      : { height: 240, cut: false },
  };
};
