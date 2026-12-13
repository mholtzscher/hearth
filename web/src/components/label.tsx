import { Label as SdkLabel } from "@ui-sdk/react/label";
import * as React from "react";

import { cn } from "../lib/utils.ts";

const Label = ({
  className,
  ...props
}: React.ComponentProps<typeof SdkLabel>) => (
  <SdkLabel
    className={(state) =>
      cn(
        "text-label flex items-center gap-2 leading-none font-medium select-none",
        typeof className === "function" ? className(state) : className
      )
    }
    {...props}
  />
);

export { Label };
