import type { z } from "zod";

import { cn } from "../../../../lib/utils";
import { useNumericReads } from "../../bindings/registry";
import type { MetricData, Resolved, SeriesData } from "../../bindings/types";
import { oldestObservation, rowSources } from "../reading-list/reading-rows";
import { arrivalOf, drawGauge } from "./drawn";
import type { GaugeReading } from "./drawn";
import { BandWords, GaugeFrame, MetaLine, Probe, RowBar } from "./parts";
import type { gaugeListSchema } from "./schema";

/**
 * Several scaled readings, each a row of three fixed lines: its name beside
 * its band words, its bar, and a meta line. Two columns from a 460px content
 * width.
 */
export const GaugeList = ({
  title,
  rows,
}: {
  title: string;
  rows: GaugeReading[];
}) => {
  const drawn = rows.map((row) => drawGauge(row));
  return (
    <GaugeFrame
      title={title}
      observedAt={oldestObservation(drawn)}
      observedLabel="Oldest reading"
      arrivals={drawn.flatMap((row) => {
        const arrival = arrivalOf(row);
        return arrival ? [{ ...arrival, key: row.key }] : [];
      })}
      sources={rowSources(
        rows.map((row) => ({
          key: row.key,
          name: row.name,
          resource: row.resource,
        }))
      )}
    >
      <ul className="grid list-none gap-x-6 gap-y-3.5 @min-[460px]:grid-cols-2">
        {drawn.map((row) => {
          const dimmed = row.status.value === "dimmed";
          return (
            <li key={row.key} className="grid min-w-0 gap-1.5">
              <span className="sr-only">{row.sentence}</span>
              <span
                aria-hidden="true"
                className="flex h-[21px] min-w-0 items-center gap-3"
              >
                <span
                  className={cn(
                    "text-label min-w-0 flex-1 truncate",
                    dimmed ? "text-gray-8" : "text-gray-9"
                  )}
                >
                  {row.name}
                </span>
                <BandWords drawn={row} />
              </span>
              <Probe drawn={row} className="-my-0.5 py-0.5">
                <RowBar drawn={row} />
              </Probe>
              <MetaLine drawn={row} />
            </li>
          );
        })}
      </ul>
    </GaugeFrame>
  );
};

const metricOf = (
  resource: Resolved<MetricData | SeriesData>
): Resolved<MetricData> => ({
  ...resource,
  data: resource.data && "value" in resource.data ? resource.data : undefined,
});

export const BoundGaugeList = ({
  title,
  rows,
}: z.infer<typeof gaugeListSchema>) => {
  const reads = useNumericReads(rows.map((row) => ({ source: row.source })));
  return (
    <GaugeList
      title={title}
      rows={rows.map((row, index) => ({
        key: `${index}:${row.source.entity_id}:${row.source.field ?? ""}`,
        name: row.label ?? reads[index].metadata?.label ?? "Reading",
        resource: metricOf(reads[index]),
      }))}
    />
  );
};
