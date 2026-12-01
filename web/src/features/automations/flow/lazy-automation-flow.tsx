import { lazy, Suspense } from "react";

import { Card } from "../../../components/card";
import type { AutomationFlowProps } from "./automation-flow";

const Flow = lazy(async () => {
  const module = await import("./automation-flow");
  return { default: module.AutomationFlow };
});

/**
 * The Automation flow, loaded on first use so React Flow stays out of the main
 * bundle. While it loads, a quiet frame holds its place.
 */
export const LazyAutomationFlow = (props: AutomationFlowProps) => (
  <Suspense
    fallback={
      <Card
        aria-busy="true"
        className={
          props.variant === "preview"
            ? "border-gray-4 bg-background h-60 p-0"
            : "border-gray-4 bg-background h-full min-h-[420px] p-0"
        }
      />
    }
  >
    <Flow {...props} />
  </Suspense>
);
