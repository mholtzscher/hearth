import { useId, useLayoutEffect, useRef, useState } from "react";
import type { KeyboardEvent } from "react";
import type { z } from "zod";

import { cn } from "../../../../lib/utils";
import { useOutlook } from "../../bindings/outlook";
import type { OutlookReading } from "../../bindings/outlook";
import type { Resolved } from "../../bindings/types";
import { StatusDot } from "../../controls/status-dot";
import { DataCard } from "../data-card";
import { fill, LevelBar, ToneWords, wordTone } from "../gauge/parts";
import { useMinuteClock } from "../observation";
import { Reading } from "../reading";
import { cardStatus } from "../status";
import {
  concerning,
  drawOutlook,
  peakOf,
  shownOutlook,
  worstText,
} from "./model";
import type {
  DrawnOutlook,
  OutlookBand,
  OutlookDay,
  OutlookPoint,
  OutlookRow,
} from "./model";
import type { outlookSchema } from "./schema";
import { useTip } from "./tip";
import type { Tip } from "./tip";

type Props = z.infer<typeof outlookSchema>;

/** A tab's tooltip: "Wednesday, Nov 11 · worst: Ragweed Pollen, Extreme". */
const worstTip = (day: OutlookDay, point: OutlookPoint | undefined) => (
  <span className="text-gray-9 truncate">
    {day.long}, {day.dated} · {worstText(point)}
  </span>
);

/** The arrow keys wrap between the first and last day. */
const tabKeys: Record<string, (index: number, last: number) => number> = {
  ArrowLeft: (index, last) => (index === 0 ? last : index - 1),
  ArrowRight: (index, last) => (index === last ? 0 : index + 1),
  Home: () => 0,
  End: (_index, last) => last,
};

/**
 * One tab per upcoming day. A tab carries its day and, from a 400px card, its
 * date; a 2px underline marks a day whose worst band is elevated or high.
 */
const DayTabs = ({
  id,
  label,
  drawn,
  selected,
  dimmed,
  tip,
  onSelect,
}: {
  id: string;
  label: string;
  drawn: DrawnOutlook;
  selected: OutlookDay;
  dimmed: boolean;
  tip: Tip;
  onSelect: (day: OutlookDay) => void;
}) => {
  const { days, dayWorst } = drawn;
  const strip = useRef<HTMLDivElement>(null);
  const shown = selected.date;
  // When the days scroll sideways, the selected day stays in view; the page never scrolls.
  useLayoutEffect(() => {
    const list = strip.current;
    const tab = list?.querySelector<HTMLElement>(`[data-date="${shown}"]`);
    if (!list || !tab) {
      return;
    }
    const left = tab.offsetLeft - list.offsetLeft;
    if (left < list.scrollLeft) {
      list.scrollLeft = left;
    } else if (left + tab.offsetWidth > list.scrollLeft + list.clientWidth) {
      list.scrollLeft = left + tab.offsetWidth - list.clientWidth;
    }
  }, [shown]);
  const onKeyDown = (event: KeyboardEvent<HTMLButtonElement>) => {
    const move = tabKeys[event.key];
    if (!move) {
      return;
    }
    event.preventDefault();
    const next = days[move(selected.index, days.length - 1)];
    // Selection follows focus.
    onSelect(next);
    strip.current
      ?.querySelector<HTMLElement>(`[data-date="${next.date}"]`)
      ?.focus();
  };
  return (
    <div
      ref={strip}
      role="tablist"
      aria-label={`${label} days`}
      data-slot="outlook-days"
      className="-mx-1 flex gap-0.5 overflow-x-auto px-1 py-1"
    >
      {days.map((day) => {
        const isSelected = day.date === selected.date;
        const point = dayWorst[day.index];
        const marked = concerning(point);
        return (
          <button
            key={day.date}
            type="button"
            role="tab"
            id={`${id}-tab-${day.date}`}
            data-slot="outlook-day"
            data-date={day.date}
            aria-selected={isSelected}
            aria-controls={`${id}-panel`}
            tabIndex={isSelected ? 0 : -1}
            className="group/day aria-selected:border-gray-6 aria-selected:bg-gray-2 hover:border-gray-4 grid min-w-12 flex-1 cursor-pointer justify-items-center gap-1.5 rounded-md border border-transparent px-1 py-1.5 @min-[400px]:px-1.5"
            onClick={() => {
              onSelect(day);
              tip.hide();
            }}
            onKeyDown={onKeyDown}
            onPointerEnter={(event) => {
              if (event.pointerType !== "touch") {
                tip.show(event.currentTarget, worstTip(day, point));
              }
            }}
            onPointerLeave={() => tip.hide()}
          >
            <span className="grid justify-items-center">
              <span
                className={cn(
                  "text-label text-gray-8",
                  !dimmed && "group-aria-selected/day:text-foreground"
                )}
              >
                {day.short}
              </span>
              <span className="text-caption text-gray-8 hidden @min-[400px]:block">
                {day.dated}
              </span>
            </span>
            <span className="sr-only"> · {worstText(point)}</span>
            <span
              data-slot="outlook-mark"
              data-marked={marked || undefined}
              data-tone={point?.band?.tone}
              className={cn(
                "h-0.5 w-full rounded-xs",
                marked &&
                  (dimmed ? "bg-gray-6" : fill[point?.band?.tone ?? "neutral"])
              )}
            />
          </button>
        );
      })}
    </div>
  );
};

/** The quiet line that names the week's peak; activating it selects that day. */
const PeakLine = ({
  drawn,
  dimmed,
  onSelect,
}: {
  drawn: DrawnOutlook;
  dimmed: boolean;
  onSelect: (day: OutlookDay) => void;
}) => {
  const peak = peakOf(drawn.worst);
  if (peak.kind !== "peak") {
    return (
      <p
        data-slot="outlook-peak"
        className="text-label text-muted-foreground mt-1 h-[21px] truncate"
      >
        {peak.text}
      </p>
    );
  }
  return (
    <button
      type="button"
      data-slot="outlook-peak"
      title={peak.text}
      className="text-label text-muted-foreground mt-1 flex h-[21px] max-w-full min-w-0 cursor-pointer items-center gap-1 rounded-xs text-start"
      onClick={() => onSelect(peak.day)}
    >
      <span className="shrink-0 @min-[400px]:hidden">{peak.lead.short}</span>
      <span className="hidden shrink-0 @min-[400px]:inline">
        {peak.lead.long}
      </span>
      <span className="truncate">
        {peak.name}{" "}
        <span className={dimmed ? "text-gray-8" : wordTone[peak.tone]}>
          {peak.words}
        </span>
      </span>
    </button>
  );
};

/**
 * What the row's visible text leaves to the tooltip, for a screen reader: the
 * band's extent, and a continuous value when a detail takes its place.
 */
const heardBeyond = (band: OutlookBand): string =>
  [
    band.extent,
    band.scale.kind === "continuous" ? band.valueText : undefined,
    band.detail,
  ]
    .filter(Boolean)
    .join(", ");

const rowLine = "flex h-[21px] min-w-0 items-center gap-3";
const rowName = "text-label min-w-0 flex-1 truncate";

/** A series on the selected day: its band words, its level bar, and its detail. */
const SeriesRow = ({
  point,
  first,
  dimmed,
  tip,
}: {
  point: OutlookPoint;
  first: boolean;
  dimmed: boolean;
  tip: Tip;
}) => {
  const { band } = point;
  const read = (element: HTMLElement) =>
    tip.show(
      element,
      <>
        <span className="text-foreground flex items-center gap-1.5 font-medium">
          {band && <StatusDot tone={band.tone} />}
          {point.words}
        </span>
        {band && <span className="text-muted-foreground">{band.extent}</span>}
        {band?.scale.kind === "continuous" && (
          <span className="text-gray-9">{band.valueText}</span>
        )}
        {band?.detail && <span className="text-gray-9">{band.detail}</span>}
      </>
    );
  const onKeyDown = (event: KeyboardEvent<HTMLButtonElement>) => {
    if (event.key === "Escape" && tip.open) {
      event.stopPropagation();
      tip.hide();
      return;
    }
    const step = { ArrowUp: -1, ArrowDown: 1 }[event.key];
    if (step === undefined) {
      return;
    }
    event.preventDefault();
    const rows = [
      ...(event.currentTarget
        .closest('[data-slot="outlook-rows"]')
        ?.querySelectorAll<HTMLElement>(
          // A missing series is not focusable; step over it.
          '[data-slot="outlook-row"]:not([data-missing])'
        ) ?? []),
    ];
    rows[rows.indexOf(event.currentTarget) + step]?.focus();
  };
  return (
    <button
      type="button"
      data-slot="outlook-row"
      data-absent={band ? undefined : true}
      tabIndex={first ? 0 : -1}
      className="grid w-full cursor-default gap-1 rounded-xs py-2 text-start"
      onPointerEnter={(event) => {
        if (event.pointerType !== "touch") {
          read(event.currentTarget);
        }
      }}
      onPointerLeave={(event) => {
        if (event.pointerType !== "touch") {
          tip.hide();
        }
      }}
      onPointerUp={(event) => {
        if (event.pointerType === "touch") {
          read(event.currentTarget);
        }
      }}
      onFocus={(event) => read(event.currentTarget)}
      onBlur={() => tip.hide()}
      onKeyDown={onKeyDown}
    >
      <span className={rowLine}>
        <span className={cn(rowName, dimmed ? "text-gray-8" : "text-gray-9")}>
          {point.name}
          <span className="sr-only">, {point.day.long}:</span>
        </span>
        {band ? (
          <>
            <ToneWords words={point.words} tone={band.tone} dimmed={dimmed} />
            <span className="sr-only">, {heardBeyond(band)}</span>
          </>
        ) : (
          <span className="text-label text-gray-8">{point.words}</span>
        )}
      </span>
      <span className="flex h-[18px] min-w-0 items-center gap-3">
        <span className="min-w-0 flex-1">
          {band ? (
            <LevelBar
              scale={band.scale}
              value={band.value}
              maximum={band.maximum}
              dimmed={dimmed}
            />
          ) : (
            <span className="border-gray-5 block h-1.5 rounded-xs border border-dashed" />
          )}
        </span>
        <span
          aria-hidden="true"
          className="text-caption text-gray-8 w-[5.5rem] shrink-0 truncate text-right"
        >
          {band ? (band.detailValue ?? band.valueText) : ""}
        </span>
      </span>
    </button>
  );
};

/** A configured series the Entity's support no longer declares keeps its row. */
const MissingRow = ({ row }: { row: OutlookRow }) => (
  <div data-slot="outlook-row" data-missing className="grid gap-1 py-2">
    <span className={rowLine}>
      <span className={cn(rowName, "text-gray-8")}>{row.name}</span>
      <span className="text-label text-gray-8">Not in this forecast</span>
    </span>
    <span className="h-[18px]" />
  </div>
);

const OutlookDays = ({
  label,
  drawn,
  dimmed,
}: {
  label: string;
  drawn: DrawnOutlook;
  dimmed: boolean;
}) => {
  const id = useId();
  const tip = useTip();
  const [picked, setPicked] = useState<string>();
  const { days, rows } = drawn;
  // The card opens on today; a picked day that has passed falls back to it.
  const day = days.find((candidate) => candidate.date === picked) ?? days[0];
  const select = (next: OutlookDay) => setPicked(next.date);
  const firstRead = rows.findIndex((row) => row.points);
  return (
    <>
      <DayTabs
        id={id}
        label={label}
        drawn={drawn}
        selected={day}
        dimmed={dimmed}
        tip={tip}
        onSelect={select}
      />
      <PeakLine drawn={drawn} dimmed={dimmed} onSelect={select} />
      <div
        role="tabpanel"
        id={`${id}-panel`}
        aria-labelledby={`${id}-tab-${day.date}`}
        data-slot="outlook-panel"
        className="mt-3"
      >
        <p
          data-slot="outlook-day-heading"
          className={cn(
            "text-label h-[21px] truncate",
            dimmed ? "text-gray-8" : "text-foreground"
          )}
        >
          {day.long}, {day.dated}
        </p>
        <ul
          data-slot="outlook-rows"
          className={cn(
            "mt-1 grid list-none gap-x-6",
            // A lone series keeps the card's full width.
            rows.length > 1 && "@min-[460px]:grid-cols-2"
          )}
        >
          {rows.map((row, index) => {
            const point = row.points?.[day.index];
            return (
              <li key={row.key} className="border-border min-w-0 border-t">
                {point ? (
                  <SeriesRow
                    point={point}
                    first={index === firstRead}
                    dimmed={dimmed}
                    tip={tip}
                  />
                ) : (
                  <MissingRow row={row} />
                )}
              </li>
            );
          })}
        </ul>
      </div>
      {tip.tip}
    </>
  );
};

const OutlookBody = ({
  label,
  drawn,
  dimmed,
}: {
  label: string;
  drawn: DrawnOutlook | undefined;
  dimmed: boolean;
}) => {
  if (!drawn) {
    return (
      <p aria-hidden="true">
        <Reading as="span" value="empty">
          —
        </Reading>
      </p>
    );
  }
  if (drawn.days.length === 0) {
    return <p>Every day in the last outlook has passed.</p>;
  }
  return <OutlookDays label={label} drawn={drawn} dimmed={dimmed} />;
};

/**
 * A daily outlook as a day picker with a quiet peak: a tab per upcoming day,
 * one line naming the week's worst day, and every shown series for the
 * selected day. The card opens on today.
 */
export const Outlook = ({
  label,
  resource,
  series,
  periods,
}: {
  /** The card's title; the Entity's name when omitted. */
  label?: string;
  resource: Resolved<OutlookReading>;
  /** Series keys to show, in order; every series in support order when omitted. */
  series?: string[];
  /** Upcoming days to show; every upcoming day when omitted. */
  periods?: number;
}) => {
  const status = cardStatus(resource);
  const now = useMinuteClock();
  const data = status.value === "empty" ? undefined : resource.data;
  const drawn = data ? drawOutlook(data, now, { series, periods }) : undefined;
  const { metadata } = resource;
  const title = label ?? metadata?.label ?? "Outlook";
  return (
    <DataCard
      className="@container"
      title={title}
      status={status.entries}
      observedAt={data?.observed_at}
      arrival={
        data && drawn
          ? {
              updatedAt: data.observed_at,
              shown: shownOutlook(drawn),
              eligible: status.glows,
            }
          : undefined
      }
      sources={
        metadata
          ? [
              {
                entityId: metadata.id,
                label: metadata.label,
                availability: metadata.availability,
                enabled: metadata.enabled,
              },
            ]
          : []
      }
      sourceExtra={
        <p>
          Modeled outlook from the bound Entity&apos;s Adapter; past days are
          hidden. A day is underlined when its worst series is elevated or high.
        </p>
      }
    >
      <div data-slot="outlook-body" data-value={status.value}>
        <OutlookBody
          label={title}
          drawn={drawn}
          dimmed={status.value === "dimmed"}
        />
      </div>
    </DataCard>
  );
};

export const BoundOutlook = ({ label, source, series, periods }: Props) => (
  <Outlook
    label={label}
    resource={useOutlook(source)}
    series={series}
    periods={periods}
  />
);
