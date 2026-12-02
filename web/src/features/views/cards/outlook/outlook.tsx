// Placeholder: the Outlook card's layout is pending the prototype decision (O1 in
// specs/daily-outlook.md). It only shows each series' band words per upcoming day.
import type { z } from "zod";

import { useOutlook } from "../../bindings/outlook";
import type {
  OutlookCell,
  OutlookReading,
  OutlookSeries,
} from "../../bindings/outlook";
import { DataCard } from "../data-card";
import { upcomingDays } from "../forecast/upcoming";
import { bandIndex } from "../gauge/scale";
import { useMinuteClock } from "../observation";
import { Reading } from "../reading";
import { cardStatus } from "../status";
import type { outlookSchema } from "./schema";

type Props = z.infer<typeof outlookSchema>;

const weekday = (date: string) =>
  new Intl.DateTimeFormat("en-US", { weekday: "short" }).format(
    new Date(`${date}T12:00:00`)
  );

const cellWords = (cell: OutlookCell | undefined): string => {
  const scale = cell?.quantity.scale;
  return cell && scale
    ? scale.bands[bandIndex(scale, cell.value)].words
    : "No forecast";
};

interface Row {
  key: string;
  name: string;
  /** Absent when support no longer declares the configured series. */
  days?: { date: string; words: string }[];
}

const outlookRows = (
  data: OutlookReading,
  days: OutlookReading["periods"],
  selected: string[] | undefined
): Row[] => {
  const declared = new Map<string, OutlookSeries>(
    data.series.map((series) => [series.key, series])
  );
  return (selected ?? data.series.map((series) => series.key)).map((key) => {
    const series = declared.get(key);
    return series
      ? {
          key,
          name: series.name,
          days: days.map((day) => ({
            date: day.date,
            words: cellWords(day.cells[key]),
          })),
        }
      : { key, name: key };
  });
};

const OutlookRows = ({ rows }: { rows: Row[] }) => (
  <ul className="text-label grid list-none gap-2">
    {rows.map((row) => (
      <li key={row.key} aria-label={row.name}>
        <span className="text-foreground">{row.name}</span>
        {row.days ? (
          <ul className="text-muted-foreground flex list-none flex-wrap gap-x-3">
            {row.days.map((day) => (
              <li key={day.date}>
                {weekday(day.date)} {day.words}
              </li>
            ))}
          </ul>
        ) : (
          <p className="text-muted-foreground">Not in this forecast</p>
        )}
      </li>
    ))}
  </ul>
);

const OutlookBody = ({
  data,
  rows,
  dayCount,
}: {
  data: OutlookReading | undefined;
  rows: Row[];
  dayCount: number;
}) => {
  if (!data) {
    return (
      <p aria-hidden="true">
        <Reading as="span" value="empty">
          —
        </Reading>
      </p>
    );
  }
  if (dayCount === 0) {
    return <p>Every day in the last outlook has passed.</p>;
  }
  return <OutlookRows rows={rows} />;
};

export const BoundOutlook = ({ label, source, series, periods }: Props) => {
  const resource = useOutlook(source);
  const status = cardStatus(resource);
  const now = useMinuteClock();
  const data = status.value === "empty" ? undefined : resource.data;
  const days = data ? upcomingDays(data.periods, now, periods ?? 8) : [];
  const rows = data ? outlookRows(data, days, series) : [];
  const { metadata } = resource;
  return (
    <DataCard
      title={label ?? "Daily outlook"}
      status={status.entries}
      observedAt={data?.observed_at}
      arrival={
        data
          ? {
              updatedAt: data.observed_at,
              shown: JSON.stringify(rows),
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
          hidden.
        </p>
      }
    >
      <div data-slot="outlook-body" data-value={status.value}>
        <OutlookBody data={data} rows={rows} dayCount={days.length} />
      </div>
    </DataCard>
  );
};
