import type { z } from "zod";

import { useNumericReads } from "../../bindings/registry";
import type { MetricData, Resolved } from "../../bindings/types";
import { drawGauge } from "./drawn";
import { BandsBar, GaugeFrame, MetaLine, Probe, WordsSlot } from "./parts";
import type { gaugeSchema } from "./schema";

/**
 * One reading drawn as its banded scale. Every slot has a fixed height, so the
 * card's height depends only on its width: the bar, a caption row naming the
 * scale's ends (hidden below a 200px content width so the card fits the 160px
 * tile grids), two lines of band words, and one meta line.
 */
export const Gauge = ({
  label,
  resource,
}: {
  label?: string;
  resource: Resolved<MetricData>;
}) => {
  const name = label ?? resource.metadata?.label ?? "Reading";
  const drawn = drawGauge({ key: "reading", name, resource });
  const { scale } = drawn;
  const first = scale?.bands[0];
  const last = scale?.bands.at(-1);
  return (
    <GaugeFrame
      title={name}
      observedAt={drawn.data?.observed_at}
      sources={
        resource.metadata
          ? [
              {
                entityId: resource.metadata.id,
                label: resource.metadata.label,
                availability: resource.metadata.availability,
                deviceId: resource.metadata.deviceId,
                enabled: resource.metadata.enabled,
              },
            ]
          : []
      }
    >
      <span className="sr-only">{drawn.sentence}</span>
      <Probe drawn={drawn}>
        <BandsBar drawn={drawn} />
      </Probe>
      <p
        aria-hidden="true"
        data-slot="gauge-caption"
        className="text-caption text-muted-foreground mt-1.5 flex h-[18px] justify-between gap-3 overflow-hidden whitespace-nowrap @max-[200px]:hidden"
      >
        <span className="truncate">{first?.words}</span>
        <span className="truncate">{last?.words}</span>
      </p>
      <WordsSlot drawn={drawn} className="mt-3" />
      <MetaLine drawn={drawn} className="mt-1" />
    </GaugeFrame>
  );
};

export const BoundGauge = ({ source, label }: z.infer<typeof gaugeSchema>) => {
  const [current] = useNumericReads([{ source }]);
  const data =
    current.data && "value" in current.data ? current.data : undefined;
  return <Gauge label={label} resource={{ ...current, data }} />;
};
