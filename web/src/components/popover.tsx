import {
  Popover,
  PopoverClose,
  PopoverContent as SdkPopoverContent,
  PopoverDescription as SdkPopoverDescription,
  PopoverTitle as SdkPopoverTitle,
  PopoverTrigger,
} from "@ui-sdk/react/popover";
import type { ComponentProps } from "react";

import { cn } from "../lib/utils.ts";

const PopoverContent = ({
  className,
  align = "center",
  sideOffset = 4,
  ...props
}: ComponentProps<typeof SdkPopoverContent>) => (
  <SdkPopoverContent
    align={align}
    sideOffset={sideOffset}
    className={(state) =>
      cn(
        "rounded-card bg-popover text-label text-popover-foreground flex flex-col gap-2.5 overflow-auto overscroll-contain p-[22px] text-start font-normal tracking-normal [overflow-wrap:anywhere] whitespace-normal shadow-[0_18px_60px_#0008] outline-none",
        state.presentation === "sheet"
          ? "before:bg-gray-6 max-h-(--available-height) w-full rounded-b-none pb-[max(24px,env(safe-area-inset-bottom))] [--sheet-backdrop:color-mix(in_oklch,var(--background)_60%,transparent)] before:mx-auto before:-mt-2.5 before:mb-[18px] before:block before:h-1 before:w-8 before:shrink-0 before:rounded-xs"
          : "max-h-[min(720px,var(--available-height,calc(100dvh-24px)))] w-[min(440px,calc(100vw-24px))]",
        typeof className === "function" ? className(state) : className
      )
    }
    {...props}
  />
);

const PopoverTitle = ({
  className,
  ...props
}: ComponentProps<typeof SdkPopoverTitle>) => (
  <SdkPopoverTitle
    className={(state) =>
      cn(
        "font-medium",
        typeof className === "function" ? className(state) : className
      )
    }
    {...props}
  />
);

const PopoverDescription = ({
  className,
  ...props
}: ComponentProps<typeof SdkPopoverDescription>) => (
  <SdkPopoverDescription
    className={(state) =>
      cn(
        "text-muted-foreground",
        typeof className === "function" ? className(state) : className
      )
    }
    {...props}
  />
);

export {
  Popover,
  PopoverClose,
  PopoverContent,
  PopoverDescription,
  PopoverTitle,
  PopoverTrigger,
};
