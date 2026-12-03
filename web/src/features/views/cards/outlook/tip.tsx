import { useEffect, useState } from "react";
import type { CSSProperties, ReactNode } from "react";
import { createPortal } from "react-dom";

interface Shown {
  owner: HTMLElement;
  anchor: CSSProperties;
  content: ReactNode;
}

/** Below the element, held to the nearer edge of the viewport so it never overflows. */
const anchorFor = (element: HTMLElement): CSSProperties => {
  const box = element.getBoundingClientRect();
  const top = box.bottom + 8;
  return box.left + box.width / 2 < window.innerWidth / 2
    ? { top, left: box.left }
    : { top, right: window.innerWidth - box.right };
};

/**
 * One tooltip for the Outlook card, as the Gauge draws its own: portalled and
 * fixed to the viewport, so it floats over the page and never moves the card.
 * A tap elsewhere or a scroll closes it.
 */
export const useTip = () => {
  const [shown, setShown] = useState<Shown>();
  const open = shown !== undefined;
  const owner = shown?.owner;
  useEffect(() => {
    if (!owner) {
      return;
    }
    const close = () => setShown(undefined);
    const outside = (event: Event) => {
      if (!owner.contains(event.target as Node)) {
        close();
      }
    };
    document.addEventListener("pointerdown", outside);
    window.addEventListener("scroll", close, true);
    return () => {
      document.removeEventListener("pointerdown", outside);
      window.removeEventListener("scroll", close, true);
    };
  }, [owner]);
  const show = (element: HTMLElement, content: ReactNode) =>
    setShown({ owner: element, anchor: anchorFor(element), content });
  const hide = () => setShown(undefined);
  const tip = shown
    ? createPortal(
        <span
          aria-hidden="true"
          data-slot="outlook-tooltip"
          style={{ position: "fixed", ...shown.anchor }}
          className="bg-popover border-gray-4 text-label pointer-events-none z-50 grid max-w-[calc(100vw-16px)] min-w-36 gap-0.5 rounded-md border px-3 py-2 whitespace-nowrap shadow-[0_18px_60px_#0008]"
        >
          {shown.content}
        </span>,
        document.body
      )
    : null;
  return { tip, open, show, hide };
};

export type Tip = ReturnType<typeof useTip>;
