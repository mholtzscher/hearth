import { Switch as SdkSwitch, SwitchThumb } from "@ui-sdk/react/switch";
import * as React from "react";

import { cn } from "../lib/utils.ts";

type SwitchProps = React.ComponentProps<typeof SdkSwitch> & {
  /** The touch target is 44px high; the default target is 32px. */
  size?: "touch" | "default";
};

const Switch = ({ className, size = "default", ...props }: SwitchProps) => (
  <SdkSwitch
    data-size={size}
    className={(state) =>
      cn(
        "group/switch inline-flex w-11 shrink-0 cursor-pointer items-center justify-center rounded-md border-0 bg-transparent p-0 data-disabled:cursor-not-allowed data-disabled:opacity-50 data-[size=default]:h-8 data-[size=touch]:h-11",
        typeof className === "function" ? className(state) : className
      )
    }
    {...props}
  >
    <span
      data-slot="switch-track"
      className="rounded-card border-gray-7 bg-gray-3 ease-out-expo group-data-checked/switch:border-violet group-data-checked/switch:bg-violet group-aria-invalid/switch:border-destructive! duration-state pointer-events-none relative h-6 w-11 border transition-[background-color,border-color]"
    >
      <SwitchThumb className="bg-gray-8 ease-out-expo data-checked:bg-gray-10 duration-state absolute top-[2px] left-[2px] size-[18px] rounded-full transition-[translate,background-color] data-checked:translate-x-5" />
    </span>
  </SdkSwitch>
);

export { Switch, SdkSwitch as UnstyledSwitch };
export type { SwitchProps };
