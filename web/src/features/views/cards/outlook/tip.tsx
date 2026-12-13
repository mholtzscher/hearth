import { Tooltip, TooltipContent } from "@ui-sdk/react/tooltip";
import { useState } from "react";
import type { ReactNode } from "react";

import { useProbeDismissal } from "../use-probe-dismissal";

interface Shown {
  owner: HTMLElement;
  align: "start" | "end";
  content: ReactNode;
}

export const useTip = () => {
  const [shown, setShown] = useState<Shown>();
  const open = shown !== undefined;
  const owner = shown?.owner;
  const hide = () => setShown(undefined);
  const onOpenChange = useProbeDismissal(owner, hide);
  const show = (element: HTMLElement, content: ReactNode) => {
    const box = element.getBoundingClientRect();
    setShown({
      owner: element,
      align: box.left + box.width / 2 < window.innerWidth / 2 ? "start" : "end",
      content,
    });
  };
  const tip = (
    <Tooltip open={open} onOpenChange={onOpenChange}>
      <TooltipContent
        anchor={owner}
        side="bottom"
        align={shown?.align}
        sideOffset={8}
        aria-hidden="true"
        className="pointer-events-none m-0 overflow-visible border-0 bg-transparent p-0"
      >
        {shown && (
          <span
            data-slot="outlook-tooltip"
            className="bg-popover border-gray-4 text-label grid max-w-[calc(100vw-16px)] min-w-36 gap-0.5 rounded-md border px-3 py-2 whitespace-nowrap shadow-[0_18px_60px_#0008]"
          >
            {shown.content}
          </span>
        )}
      </TooltipContent>
    </Tooltip>
  );
  return { tip, show, hide };
};

export type Tip = ReturnType<typeof useTip>;
