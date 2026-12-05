import type { ReactNode } from "react";

import { cn } from "../../../lib/utils";
import { ArrivalDot, StatusList } from "./data-card";
import type { ValueTreatment, StatusEntry } from "./status";

export interface ReadingProps {
  as?: "p" | "span";
  value?: ValueTreatment;
  className?: string;
  children: ReactNode;
}

const emptyStatus: StatusEntry[] = [];

/** The shared large reading, with unavailable and empty treatments. */
export const Reading = ({
  as: Tag = "p",
  value,
  className,
  children,
}: ReadingProps) => (
  <Tag
    data-slot="reading"
    data-value={value}
    className={cn(
      "text-reading @max-[200px]:text-reading-narrow text-foreground data-[value=dimmed]:text-gray-8 data-[value=empty]:text-gray-6",
      className
    )}
  >
    {children}
  </Tag>
);

export const ReadingUnit = ({
  className,
  children,
}: {
  className?: string;
  children: ReactNode;
}) => (
  <small className={cn("text-label text-muted-foreground ms-1", className)}>
    {children}
  </small>
);

export interface ReadingRowProps {
  name: ReactNode;
  nameValue?: ValueTreatment;
  value?: ValueTreatment;
  arrival?: boolean;
  status?: StatusEntry[];
  /** Additional classes on the row itself. */
  className?: string;
  /** Additional content alongside the name and immediately before the value. */
  beforeValue?: ReactNode;
  /** Additional content between the value and the status list. */
  afterValue?: ReactNode;
  children: ReactNode;
}

/** A compact reading row carries its own status and afterglow. */
export const ReadingRow = ({
  name,
  nameValue,
  value,
  arrival = false,
  status = emptyStatus,
  className,
  beforeValue,
  afterValue,
  children,
}: ReadingRowProps) => (
  // Flex avoids Safari retaining a grid column sized to the loading "—" and wrapping "Off".
  <li
    data-slot="reading-row"
    className={cn(
      "not-first:border-border flex flex-wrap items-baseline gap-x-4 gap-y-0.5 py-2.5 not-first:border-t",
      className
    )}
  >
    <span
      data-slot="reading-name"
      className="text-label text-gray-9 data-[value=dimmed]:text-gray-8 min-w-0 flex-[1_1_9em] [overflow-wrap:anywhere]"
      data-value={nameValue}
    >
      {name}
    </span>
    {beforeValue}
    <span
      data-slot="reading-value"
      className="text-compact-reading text-foreground data-[value=dimmed]:text-gray-8 data-[value=empty]:text-gray-6 relative ms-auto max-w-full flex-none text-right [overflow-wrap:break-word]"
      data-value={value}
    >
      {/* Out of flow, so lighting never moves or wraps the value. */}
      <ArrivalDot
        lit={arrival}
        slot="reading-arrival"
        className="absolute inset-y-0 end-full my-auto me-1.5"
      />
      {children}
    </span>
    {afterValue}
    <StatusList className="basis-full" entries={status} />
  </li>
);
