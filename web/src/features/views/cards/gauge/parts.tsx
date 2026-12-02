import { useEffect, useRef, useState } from "react";
import type {
  CSSProperties,
  KeyboardEvent,
  PointerEvent,
  ReactNode,
} from "react";
import { createPortal } from "react-dom";

import { cn } from "../../../../lib/utils";
import type { Scale } from "../../bindings/quantity";
import type { NumericFormat } from "../../bindings/types";
import { StatusDot } from "../../controls/status-dot";
import { DataCard } from "../data-card";
import type { SourceItem } from "../data-card";
import type { Arrival } from "../observation";
import type { DrawnGauge } from "./drawn";
import { bandIndex, extentWords, position, toneOf } from "./scale";
import type { GaugeTone } from "./scale";

/** The solid fill of a reached band. */
export const fill: Record<GaugeTone, string> = {
  ok: "bg-success",
  warn: "bg-warning",
  error: "bg-destructive",
  neutral: "bg-gray-9",
};
/** An unreached band, tinted in its own tone. */
const tint: Record<GaugeTone, string> = {
  ok: "bg-success/25",
  warn: "bg-warning/25",
  error: "bg-destructive/25",
  neutral: "bg-gray-4",
};
/** Band words: only a concern leaves gray, and a dot always accompanies the words. */
export const wordTone: Record<GaugeTone, string> = {
  ok: "text-gray-9",
  warn: "text-warning",
  error: "text-destructive",
  neutral: "text-gray-9",
};

/** The grid every bar shares: one equal-width track per band. */
const tracks = (count: number): CSSProperties => ({
  gridTemplateColumns: `repeat(${count}, minmax(0, 1fr))`,
});

/** Props shared by the frame of a Gauge and a GaugeList. */
export const GaugeFrame = ({
  title,
  observedAt,
  observedLabel,
  arrival,
  arrivals,
  sources,
  className,
  children,
}: {
  title: string;
  observedAt?: string;
  observedLabel?: string;
  arrival?: Arrival;
  arrivals?: (Arrival & { key: string })[];
  sources: SourceItem[];
  className?: string;
  children: ReactNode;
}) => (
  <DataCard
    className={cn("@container h-full", className)}
    classNames={{
      // One-line titles, so a long name never adds a line.
      title: "truncate",
      body: "flex flex-col",
      timeLabel: "@max-[200px]:hidden",
      footer: "@max-[200px]:gap-2",
      sourceToggle: "@max-[200px]:-me-1 @max-[200px]:px-1",
    }}
    title={title}
    // A gauge says its status on its reserved meta line, so the header never wraps.
    status={[]}
    observedAt={observedAt}
    observedLabel={observedLabel}
    compactTimeLabel
    arrival={arrival}
    arrivals={arrivals}
    sources={sources}
  >
    {children}
  </DataCard>
);

/** The tick a continuous value draws inside its band. */
const Tick = ({
  at,
  dimmed,
  className,
}: {
  at: number;
  dimmed: boolean;
  className: string;
}) => (
  <span
    data-slot="gauge-tick"
    aria-hidden="true"
    className={cn(
      "outline-card absolute top-1/2 w-0.5 -translate-x-1/2 -translate-y-1/2 rounded-xs outline-2",
      dimmed ? "bg-gray-7" : "bg-gray-10",
      className
    )}
    style={{ left: `${at * 100}%` }}
  />
);

/** The bar of a reading with nothing to draw: loading, missing, or no scale. */
export const EmptyBar = ({ className }: { className: string }) => (
  <span
    data-slot="gauge-bar"
    data-state="empty"
    aria-hidden="true"
    className={cn("grid h-full items-center", className)}
  >
    <span className="bg-gray-3 h-2 rounded-xs" />
  </span>
);

/**
 * The Gauge card's bar: every band tinted in its own tone, the current one
 * solid and taller. A continuous value adds a tick where it sits.
 */
export const BandsBar = ({ drawn }: { drawn: DrawnGauge }) => {
  const { scale, index, data } = drawn;
  if (!scale || index === undefined || !data) {
    return <EmptyBar className="h-4" />;
  }
  const dimmed = drawn.status.value === "dimmed";
  return (
    <span
      data-slot="gauge-bar"
      data-state={dimmed ? "dimmed" : "live"}
      aria-hidden="true"
      className="relative grid h-4 items-center gap-0.5"
      style={tracks(scale.bands.length)}
    >
      {scale.bands.map((band, at) => {
        const tone = toneOf(band);
        const current = at === index;
        let color = tint[tone];
        if (dimmed) {
          color = current ? "bg-gray-6" : "bg-gray-3";
        } else if (current) {
          color = fill[tone];
        }
        return (
          <span
            key={`${band.from}:${band.words}`}
            data-slot="gauge-band"
            data-tone={tone}
            data-current={current || undefined}
            className={cn("rounded-xs", current ? "h-4" : "h-2", color)}
          />
        );
      })}
      {scale.kind === "continuous" && (
        <Tick
          at={position(scale, data.value, data.range?.maximum)}
          dimmed={dimmed}
          className="h-6"
        />
      )}
    </span>
  );
};

/**
 * A value against its scale as a row's bar. Every band up to and including
 * the value's fills in its own tone and the rest stay gray, so the longest bar
 * is the worst row.
 */
export const LevelBar = ({
  scale,
  value,
  maximum,
  dimmed,
}: {
  scale: Scale;
  value: number;
  /** The reading's declared maximum, which ends a continuous scale's last band. */
  maximum?: number;
  dimmed: boolean;
}) => {
  const index = bandIndex(scale, value);
  return (
    <span
      data-slot="gauge-bar"
      data-state={dimmed ? "dimmed" : "live"}
      aria-hidden="true"
      className="relative grid h-2.5 items-center gap-0.5"
      style={tracks(scale.bands.length)}
    >
      {scale.bands.map((band, at) => {
        const tone = toneOf(band);
        let color = "bg-gray-3";
        if (at <= index) {
          color = dimmed ? "bg-gray-6" : fill[tone];
        }
        return (
          <span
            key={`${band.from}:${band.words}`}
            data-slot="gauge-band"
            data-tone={tone}
            data-current={at === index || undefined}
            className={cn("h-1.5 rounded-xs", color)}
          />
        );
      })}
      {scale.kind === "continuous" && (
        <Tick
          at={position(scale, value, maximum)}
          dimmed={dimmed}
          className="h-3.5"
        />
      )}
    </span>
  );
};

/** A list row's bar; a reading with nothing to draw keeps an empty one. */
export const RowBar = ({ drawn }: { drawn: DrawnGauge }) => {
  const { scale, data } = drawn;
  if (!scale || !data) {
    return <EmptyBar className="h-2.5" />;
  }
  return (
    <LevelBar
      scale={scale}
      value={data.value}
      maximum={data.range?.maximum}
      dimmed={drawn.status.value === "dimmed"}
    />
  );
};

/** The band words in a slot exactly two compact lines tall. */
export const WordsSlot = ({
  drawn,
  className,
}: {
  drawn: DrawnGauge;
  className?: string;
}) => (
  <p
    aria-hidden="true"
    data-slot="gauge-words"
    data-value={drawn.status.value}
    title={drawn.words}
    className={cn(
      "text-compact-reading text-foreground data-[value=dimmed]:text-gray-8 data-[value=empty]:text-gray-6 line-clamp-2 h-[52px] shrink-0 text-balance",
      className
    )}
  >
    {drawn.words ?? "—"}
  </p>
);

/** Band words with their tone dot on one truncating line. */
export const ToneWords = ({
  words,
  tone,
  dimmed,
}: {
  words: string;
  tone: GaugeTone;
  dimmed: boolean;
}) => (
  <span
    data-slot="gauge-band-words"
    title={words}
    className={cn(
      "text-label flex max-w-[60%] min-w-0 items-center gap-1.5",
      dimmed ? "text-gray-8" : wordTone[tone]
    )}
  >
    <StatusDot tone={dimmed ? "dimmed" : tone} />
    <span className="truncate">{words}</span>
  </span>
);

/** The band words with their tone dot, for a list row's heading line. */
export const BandWords = ({ drawn }: { drawn: DrawnGauge }) =>
  drawn.words ? (
    <ToneWords
      words={drawn.words}
      tone={drawn.tone ?? "neutral"}
      dimmed={drawn.status.value === "dimmed"}
    />
  ) : (
    <span className="text-label text-gray-6">—</span>
  );

/**
 * One reserved line that never wraps: the first status in its tone, then the
 * value as words. It truncates, and the full line is its title.
 */
export const MetaLine = ({
  drawn,
  className,
}: {
  drawn: DrawnGauge;
  className?: string;
}) => {
  const { entry, valueText } = drawn;
  const full = [entry?.text, valueText].filter(Boolean).join(" · ");
  return (
    <p
      aria-hidden="true"
      data-slot="gauge-meta"
      title={full}
      className={cn(
        "text-label text-muted-foreground flex h-[21px] min-w-0 items-center gap-1.5 overflow-hidden whitespace-nowrap",
        className
      )}
    >
      {entry && (
        <>
          <StatusDot tone={entry.tone} />
          <span
            data-tone={entry.tone}
            className="data-[tone=warn]:text-warning data-[tone=error]:text-destructive shrink-0"
          >
            {entry.text}
          </span>
          {valueText && <span className="text-gray-6 shrink-0">·</span>}
        </>
      )}
      {valueText && <span className="truncate">{valueText}</span>}
    </p>
  );
};

interface Reading {
  index: number;
  anchor: CSSProperties;
}

/** Tooltip placement: edge bands hold to their edge of the bar, middle bands centre. */
const anchorFor = (bar: HTMLElement, index: number, count: number) => {
  const box = bar.getBoundingClientRect();
  const centre = (index + 0.5) / count;
  const top = box.bottom + 8;
  if (centre < 0.3) {
    return { top, left: box.left };
  }
  if (centre > 0.7) {
    return { top, right: window.innerWidth - box.right };
  }
  return {
    top,
    left: box.left + centre * box.width,
    transform: "translateX(-50%)",
  };
};

/** The tooltip's line for the current band: "Now 112", or "Now" for a category. */
const nowWordsFor = (
  drawn: DrawnGauge,
  kind: Scale["kind"],
  dimmed: boolean
): string | undefined => {
  if (!drawn.valueText) {
    return undefined;
  }
  const words = kind === "continuous" ? `Now ${drawn.valueText}` : "Now";
  return dimmed ? `${words} (last reading)` : words;
};

/**
 * Hover, tap, or focus a gauge's bar to read the band under the pointer: its
 * words, its extent, and the value when it is the current band. The tooltip
 * is portalled and fixed to the viewport, so a narrow tile's overflow never
 * clips it, and it floats outside layout, so the card never changes height.
 * The arrow keys step through the bands; Escape closes.
 */
export const Probe = ({
  drawn,
  className,
  children,
}: {
  drawn: DrawnGauge;
  className?: string;
  children: ReactNode;
}) => {
  const [reading, setReading] = useState<Reading>();
  const bar = useRef<HTMLButtonElement>(null);
  const { scale, data, index: current } = drawn;
  const count = scale?.bands.length ?? 0;
  const format: NumericFormat | undefined = data?.format;
  const open = reading !== undefined;
  useEffect(() => {
    if (!open) {
      return;
    }
    const close = () => setReading(undefined);
    const outside = (event: Event) => {
      if (!bar.current?.contains(event.target as Node)) {
        close();
      }
    };
    // A tap elsewhere, or a scroll, closes a touch reading that has no pointer leave.
    document.addEventListener("pointerdown", outside);
    window.addEventListener("scroll", close, true);
    return () => {
      document.removeEventListener("pointerdown", outside);
      window.removeEventListener("scroll", close, true);
    };
  }, [open]);
  if (!scale || !format || !data) {
    return children;
  }
  const show = (index: number) => {
    if (bar.current) {
      setReading({ index, anchor: anchorFor(bar.current, index, count) });
    }
  };
  const under = (event: PointerEvent<HTMLButtonElement>) => {
    const box = event.currentTarget.getBoundingClientRect();
    const share = (event.clientX - box.left) / box.width;
    return Math.min(count - 1, Math.max(0, Math.floor(share * count)));
  };
  const onKeyDown = (event: KeyboardEvent<HTMLButtonElement>) => {
    const step = { ArrowLeft: -1, ArrowRight: 1 }[event.key];
    if (step !== undefined) {
      event.preventDefault();
      const from = reading?.index ?? current ?? (step > 0 ? -1 : count);
      show(Math.min(count - 1, Math.max(0, from + step)));
    } else if (event.key === "Escape" && open) {
      event.stopPropagation();
      setReading(undefined);
    }
  };
  // A refresh can bring a shorter scale; a band that no longer exists closes the reading.
  const probed =
    reading !== undefined && reading.index < count ? reading.index : undefined;
  const band = probed === undefined ? undefined : scale.bands[probed];
  const isCurrent = probed !== undefined && probed === current;
  const dimmed = drawn.status.value === "dimmed";
  const extent = probed === undefined ? "" : extentWords(scale, probed, format);
  const nowWords = isCurrent
    ? nowWordsFor(drawn, scale.kind, dimmed)
    : undefined;
  return (
    <>
      <button
        ref={bar}
        type="button"
        data-slot="gauge-probe"
        aria-label={`${drawn.name} scale. Use the arrow keys to read each band.`}
        className={cn(
          "relative block w-full cursor-default rounded-xs text-start",
          className
        )}
        onPointerMove={(event) => {
          if (event.pointerType !== "touch") {
            show(under(event));
          }
        }}
        onPointerLeave={(event) => {
          if (event.pointerType !== "touch") {
            setReading(undefined);
          }
        }}
        onPointerUp={(event) => {
          if (event.pointerType === "touch") {
            show(under(event));
          }
        }}
        onBlur={() => setReading(undefined)}
        onKeyDown={onKeyDown}
      >
        {children}
        {probed !== undefined && (
          // The band being read: a hairline frame around it.
          <span
            data-slot="gauge-reading-frame"
            aria-hidden="true"
            className="border-gray-7 pointer-events-none absolute -inset-y-1 rounded-xs border"
            style={{
              left: `calc(${(probed / count) * 100}% - 2px)`,
              width: `calc(${100 / count}% + 2px)`,
            }}
          />
        )}
      </button>
      <output className="sr-only">
        {band ? [band.words, extent, nowWords].filter(Boolean).join(", ") : ""}
      </output>
      {band &&
        reading &&
        createPortal(
          <span
            aria-hidden="true"
            data-slot="gauge-tooltip"
            style={{ position: "fixed", ...reading.anchor }}
            className="bg-popover border-gray-4 text-label pointer-events-none z-50 grid min-w-36 gap-0.5 rounded-md border px-3 py-2 whitespace-nowrap shadow-[0_18px_60px_#0008]"
          >
            <span className="text-foreground flex items-center gap-1.5 font-medium">
              <StatusDot tone={toneOf(band)} />
              {band.words}
            </span>
            <span className="text-muted-foreground">{extent}</span>
            {nowWords && <span className="text-gray-9">{nowWords}</span>}
          </span>,
          document.body
        )}
    </>
  );
};
