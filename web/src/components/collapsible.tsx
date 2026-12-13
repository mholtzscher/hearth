import {
  Collapsible as SDKCollapsible,
  CollapsibleTrigger as SDKCollapsibleTrigger,
} from "@ui-sdk/react/collapsible";
import type { ComponentProps } from "react";

import { cn } from "../lib/utils.ts";

export {
  CollapsiblePanel,
  createCollapsibleController,
} from "@ui-sdk/react/collapsible";

export const Collapsible = (props: ComponentProps<typeof SDKCollapsible>) => (
  <SDKCollapsible {...props} />
);

export const CollapsibleTrigger = ({
  className,
  marker = true,
  ...props
}: ComponentProps<typeof SDKCollapsibleTrigger> & { marker?: boolean }) => (
  <SDKCollapsibleTrigger
    className={(state) =>
      cn(
        "w-full text-left data-disabled:cursor-not-allowed data-disabled:opacity-50",
        marker && "disclosure-marker",
        typeof className === "function" ? className(state) : className
      )
    }
    {...props}
  />
);
