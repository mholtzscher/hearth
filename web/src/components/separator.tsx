"use client";

import { Separator as SdkSeparator } from "@ui-sdk/react/separator";
import * as React from "react";

import { cn } from "../lib/utils.ts";

const Separator = ({
  className,
  ...props
}: React.ComponentProps<typeof SdkSeparator>) => (
  <SdkSeparator
    className={(state) =>
      cn(
        "bg-border shrink-0 data-[orientation=horizontal]:h-px data-[orientation=horizontal]:w-full data-[orientation=vertical]:w-px data-[orientation=vertical]:self-stretch",
        typeof className === "function" ? className(state) : className
      )
    }
    {...props}
  />
);

export { Separator };
