import { ChevronDownIcon } from "lucide-react";

import {
  Collapsible,
  CollapsiblePanel,
  CollapsibleTrigger,
} from "./collapsible.tsx";
import { JsonCode } from "./json-code.tsx";

export const RawJson = ({
  value,
  title = "Raw JSON",
  code,
  headingLevel = 3,
}: {
  value: unknown;
  title?: string;
  code?: string;
  headingLevel?: 2 | 3 | 4 | 5 | 6;
}) => {
  const Heading = `h${headingLevel}` as const;
  return (
    <Collapsible className="rounded-card mt-4 w-full border px-3">
      <Heading>
        <CollapsibleTrigger
          marker={false}
          className="group/raw-json text-label flex items-start justify-between rounded-md border border-transparent py-2.5 font-medium hover:underline"
        >
          {title}
          <ChevronDownIcon
            aria-hidden="true"
            data-slot="raw-json-chevron"
            className="text-muted-foreground duration-layout group-data-closed/raw-json:duration-state pointer-events-none ml-auto size-4 shrink-0 transition-transform group-data-open/raw-json:rotate-180"
          />
        </CollapsibleTrigger>
      </Heading>
      <CollapsiblePanel
        render={<section aria-label={title} />}
        className="duration-layout data-ending-style:duration-state h-(--collapsible-panel-height) overflow-hidden transition-[height] data-ending-style:h-0 data-starting-style:h-0"
      >
        <div className="pb-2.5">
          <JsonCode
            code={code ?? JSON.stringify(value, null, 2) ?? String(value)}
          />
        </div>
      </CollapsiblePanel>
    </Collapsible>
  );
};
