import {
  Timeline as SdkTimeline,
  TimelineDescription,
  TimelineItem,
  TimelineMarker,
  TimelineTime,
  TimelineTitle,
} from "@ui-sdk/react/timeline";
import { useId } from "react";
import type { ComponentProps, CSSProperties, ReactNode } from "react";

import { cn } from "../lib/utils";
import { Button, UnstyledButton } from "./button";

/**
 * The timeline's three columns: a quiet right-aligned time, a 14px marker
 * column, then words. Exported for rows that hold the columns without being an
 * entry, such as placeholders.
 */
export const timelineColumns =
  "grid grid-cols-[4.6rem_14px_minmax(0,1fr)] gap-x-2.5";

/** The inset a pressable entry's surface adds, which headings and Show earlier match. */
const insetPadding = "px-3";

/** Groups of timed entries, newest first, and anything that follows them. */
export const Timeline = ({
  className,
  children,
}: {
  className?: string;
  /** `TimelineGroup`s, then an optional `TimelineEarlierButton`. */
  children: ReactNode;
}) => (
  <div data-slot="timeline" className={cn("grid gap-1", className)}>
    {children}
  </div>
);

/** A heading and the ordered entries under it; groups after the first sit 14px lower. */
export const TimelineGroup = ({
  heading,
  headingLevel = 5,
  inset = false,
  children,
}: {
  /** The group's heading, such as "This morning" or "Yesterday". */
  heading: ReactNode;
  /** The heading element's level, one below the host's own heading. */
  headingLevel?: 2 | 3 | 4 | 5 | 6;
  /** Indents the heading to pressable entries' content. */
  inset?: boolean;
  /** `TimelineEntry` items. */
  children: ReactNode;
}) => {
  const headingId = useId();
  const Heading = `h${headingLevel}` as const;
  return (
    <section
      data-slot="timeline-group"
      className="[&:first-child>[data-slot=timeline-heading]]:mt-0"
    >
      <Heading
        id={headingId}
        data-slot="timeline-heading"
        className={cn(
          "text-label text-muted-foreground mt-3.5 mb-1 font-medium",
          inset && insetPadding
        )}
      >
        {heading}
      </Heading>
      <SdkTimeline aria-labelledby={headingId}>{children}</SdkTimeline>
    </section>
  );
};

/**
 * The marker: a `series` dot is 9px with a ring that lets a rail pass behind
 * it; a `status` dot is the 6px tone dot status words take.
 */
const markerDot = {
  series:
    "after:top-1.5 after:left-0.5 after:size-[9px] after:shadow-[0_0_0_3px_var(--gray-1)]",
  status: "after:top-[7px] after:left-1 after:size-1.5",
} as const;

export interface TimelineEntryProps {
  /** When it happened: the instant for `dateTime`, and the words shown. */
  time?: {
    dateTime: string;
    text: ReactNode;
    /** Read before the time by assistive technology only, such as the day. */
    prefix?: string;
  };
  /** The marker's color as a token, such as `var(--chart-1)`; none leaves the column empty. */
  color?: string;
  /** A chart series dot or a status tone dot. */
  marker?: keyof typeof markerDot;
  /** A 1px rail through the marker column, joining entries. */
  rail?: boolean;
  /** Still awaiting an outcome: the dot breathes (Pending). */
  pending?: boolean;
  /** The entry's words. */
  children: ReactNode;
  /** A block under the words, such as a pulse strip. */
  detail?: ReactNode;
  /** Makes the entry one press target with a selected state. */
  press?: {
    pressed: boolean;
    onPress: () => void;
  };
  /** `data-*` attributes for the entry, such as an id callers find it by. */
  attributes?: Record<`data-${string}`, string>;
}

/** One timed entry: time, marker and words, optionally one press target. */
export const TimelineEntry = ({
  time,
  color,
  marker = "series",
  rail = true,
  pending = false,
  children,
  detail,
  press,
  attributes,
}: TimelineEntryProps) => {
  const timeCell = time && (
    <TimelineTime
      className="text-muted-foreground text-right whitespace-nowrap"
      dateTime={time.dateTime}
    >
      {time.prefix && <span className="sr-only">{time.prefix}, </span>}
      {time.text}
    </TimelineTime>
  );
  const cells = (
    <>
      {timeCell ?? <span />}
      <TimelineMarker
        className={cn(
          "relative",
          rail &&
            "before:bg-gray-4 before:absolute before:inset-y-0 before:left-1.5 before:w-px before:content-['']",
          color &&
            "after:absolute after:rounded-full after:bg-(--timeline-color) after:content-['']",
          color && markerDot[marker],
          color && pending && "motion-safe:after:animate-pending"
        )}
      />
      <div className={cn("min-w-0", !press && "pb-2.5")}>
        <TimelineTitle render={<span />}>{children}</TimelineTitle>
        {detail && <TimelineDescription>{detail}</TimelineDescription>}
      </div>
    </>
  );
  const style = color
    ? ({ "--timeline-color": color } as CSSProperties)
    : undefined;
  if (!press) {
    return (
      <TimelineItem
        {...attributes}
        className={cn(timelineColumns, "min-h-[30px] gap-y-0")}
        style={style}
      >
        {cells}
      </TimelineItem>
    );
  }
  return (
    <TimelineItem {...attributes} style={style}>
      {/* Rows are 44px for touch and on phones; a mouse at a desk gets 36px. */}
      <UnstyledButton
        data-timeline-entry-press
        aria-pressed={press.pressed}
        onClick={() => press.onPress()}
        className={cn(
          timelineColumns,
          insetPadding,
          "text-label hover:bg-gray-2 aria-pressed:bg-violet-soft aria-pressed:hover:bg-violet-soft tablet:pointer-fine:min-h-9 tablet:pointer-fine:py-2 min-h-11 w-full cursor-pointer items-start rounded-md py-3 text-start transition-colors aria-pressed:shadow-[inset_0_0_0_1px_var(--violet)]"
        )}
      >
        {cells}
      </UnstyledButton>
    </TimelineItem>
  );
};

/**
 * Show earlier: an outline touch button under the entries, lined up with
 * their words, and at the start in a container under 420px.
 */
export const TimelineEarlierButton = ({
  inset = false,
  className,
  ...props
}: ComponentProps<typeof Button> & {
  /** Lines up with pressable entries' words. */
  inset?: boolean;
}) => (
  <Button
    variant="outline"
    size="touch"
    type="button"
    className={cn(
      "mt-1.5 justify-self-start @max-[420px]:ms-0",
      inset ? "ms-[calc(4.6rem+46px)]" : "ms-[calc(4.6rem+34px)]",
      className
    )}
    {...props}
  />
);
