import type { Tooltip } from "@ui-sdk/react/tooltip";
import { useEffect, useEffectEvent } from "react";
import type { ComponentProps } from "react";

export const useProbeDismissal = (
  owner: HTMLElement | undefined,
  close: () => void
): ComponentProps<typeof Tooltip>["onOpenChange"] => {
  const onScroll = useEffectEvent(close);
  useEffect(() => {
    if (!owner) {
      return;
    }
    window.addEventListener("scroll", onScroll, true);
    return () => window.removeEventListener("scroll", onScroll, true);
  }, [owner]);

  return (open, details) => {
    // The chart is an anchor, not a TooltipTrigger. Its tap ends with a click
    // the SDK sees as outside, after pointerup has updated the reading.
    const target = details.event?.target;
    if (
      details.reason === "outside-press" &&
      target instanceof Node &&
      owner?.contains(target)
    ) {
      details.cancel();
      return;
    }
    if (!open) {
      close();
    }
  };
};
