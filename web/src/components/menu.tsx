import {
  Menu,
  MenuContent as SdkMenuContent,
  MenuItem as SdkMenuItem,
  MenuTrigger,
} from "@ui-sdk/react/menu";
import type { ComponentProps } from "react";

import { cn } from "../lib/utils.ts";

const MenuContent = ({
  className,
  sideOffset = 4,
  ...props
}: ComponentProps<typeof SdkMenuContent>) => (
  <SdkMenuContent
    sideOffset={sideOffset}
    className={(state) =>
      cn(
        "rounded-card bg-popover text-label text-popover-foreground flex max-h-(--available-height) max-w-(--available-width) scroll-py-1.5 flex-col gap-0.5 overflow-auto overscroll-contain p-1.5 text-start font-normal tracking-normal [overflow-wrap:anywhere] whitespace-normal shadow-[0_18px_60px_#0008] outline-none",
        typeof className === "function" ? className(state) : className
      )
    }
    {...props}
  />
);

const MenuItem = ({
  className,
  ...props
}: ComponentProps<typeof SdkMenuItem>) => (
  <SdkMenuItem
    className={(state) =>
      cn(
        "text-label data-highlighted:bg-gray-3 flex shrink-0 cursor-pointer items-center gap-2.5 rounded-md px-2 py-1.5 text-start data-disabled:cursor-not-allowed data-disabled:opacity-50 data-pending:cursor-progress",
        typeof className === "function" ? className(state) : className
      )
    }
    {...props}
  />
);

export { Menu, MenuContent, MenuItem, MenuTrigger };
