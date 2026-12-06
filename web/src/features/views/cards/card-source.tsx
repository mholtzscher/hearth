import { ArrowUpRightIcon } from "lucide-react";
import { useState } from "react";
import type { ReactNode } from "react";
import { Link } from "react-router-dom";

import {
  DetailsSurface,
  detailTime,
} from "../../../components/details-surface";
import { cn } from "../../../lib/utils";
import type { ResourceMetadata } from "../bindings/types";
import { useDeviceName } from "./device-name";
import { observationAge } from "./observation";

export interface SourceItem {
  entityId: string;
  label: string;
  availability?: ResourceMetadata["availability"];
  enabled?: boolean;
  deviceId?: string;
}

const availabilityLabel = (
  availability: NonNullable<SourceItem["availability"]>
) => {
  if (availability === "available") {
    return "Available";
  }
  if (availability === "unavailable") {
    return "Unavailable";
  }
  return "Unknown";
};

const singleSource = (sources: SourceItem[]) =>
  sources.length === 1 ? sources[0] : undefined;

const linkClass =
  "text-link focus-visible:outline-ring max-tablet:min-h-11 inline-flex min-h-7 items-center underline underline-offset-[3px] focus-visible:outline-2 focus-visible:outline-offset-3";

const DeviceFact = ({
  deviceId,
  open,
}: {
  deviceId: string;
  open: boolean;
}) => {
  const name = useDeviceName(deviceId, open);
  return (
    <div className="grid gap-[3px]">
      <dt className="text-label text-muted-foreground">Device</dt>
      <dd>
        <Link className={linkClass} to={`/devices/${deviceId}`}>
          {name ?? "Device details"}
        </Link>
        <code className="text-label text-muted-foreground mt-1 block">
          {deviceId}
        </code>
      </dd>
    </div>
  );
};

const EntityFacts = ({
  source,
  open,
}: {
  source: SourceItem;
  open: boolean;
}) => (
  <>
    {source.availability !== undefined && (
      <div className="grid gap-[3px]">
        <dt className="text-label text-muted-foreground">
          Entity availability
        </dt>
        <dd>{availabilityLabel(source.availability)}</dd>
      </div>
    )}
    {source.enabled !== undefined && (
      <div className="grid gap-[3px]">
        <dt className="text-label text-muted-foreground">Entity enablement</dt>
        <dd>{source.enabled ? "Enabled" : "Disabled"}</dd>
      </div>
    )}
    {source.deviceId && <DeviceFact deviceId={source.deviceId} open={open} />}
  </>
);

/** Source is out of the grid flow: an anchored popover at a desk, a focus-contained sheet on phones. */
export const CardSource = ({
  title,
  observedAt,
  observedLabel,
  now,
  sources,
  toggleClassName,
  children,
}: {
  title: string;
  observedAt?: string;
  observedLabel: string;
  now: number;
  sources: SourceItem[];
  toggleClassName?: string;
  children?: ReactNode;
}) => {
  const [open, setOpen] = useState(false);
  const age = observedAt ? observationAge(observedAt, now, "long") : undefined;
  const single = singleSource(sources);
  const trigger = (
    <button
      type="button"
      data-slot="source-toggle"
      className={cn(
        "text-muted-foreground hover:bg-gray-2 hover:text-foreground max-tablet:relative max-tablet:after:absolute max-tablet:after:inset-x-0 max-tablet:after:-inset-y-2 ms-auto -me-1.5 inline-flex min-h-7 shrink-0 items-center gap-1 rounded-md px-1.5 py-0 whitespace-nowrap pointer-coarse:relative pointer-coarse:after:absolute pointer-coarse:after:inset-x-0 pointer-coarse:after:-inset-y-2",
        toggleClassName
      )}
      aria-expanded={open}
    >
      Source
      <ArrowUpRightIcon className="size-3.5" aria-hidden="true" />
    </button>
  );
  return (
    <DetailsSurface
      open={open}
      onOpenChange={setOpen}
      trigger={trigger}
      title={observedAt ? "Reading details" : "Source details"}
      description={title}
    >
      {(observedAt ||
        single?.availability !== undefined ||
        single?.enabled !== undefined ||
        single?.deviceId !== undefined) && (
        <dl className="m-0 grid gap-4">
          {observedAt && (
            <div className="grid gap-[3px]">
              <dt className="text-label text-muted-foreground">
                {observedLabel === "Observed"
                  ? "Observed at"
                  : `${observedLabel} observed at`}
              </dt>
              <dd>
                {Number.isFinite(Date.parse(observedAt)) ? (
                  <time dateTime={observedAt}>{detailTime(observedAt)}</time>
                ) : (
                  "Unavailable"
                )}
              </dd>
            </div>
          )}
          {age && (
            <div className="grid gap-[3px]">
              <dt className="text-label text-muted-foreground">
                Observation age
              </dt>
              <dd>{age}</dd>
            </div>
          )}
          {single && <EntityFacts source={single} open={open} />}
        </dl>
      )}
      {sources.length > 0 && (
        <section className="border-gray-4 mt-[22px] border-t pt-[18px]">
          <h3 className="text-label font-medium">
            {sources.length === 1 ? "Source" : "Sources"}
          </h3>
          <ul className="mt-2.5 grid list-none gap-4 p-0">
            {sources.map((source) => (
              <li key={source.entityId}>
                <Link className={linkClass} to={`/entities/${source.entityId}`}>
                  {source.label}
                </Link>
                <code className="text-label text-muted-foreground mt-1 block">
                  {source.entityId}
                </code>
                {!single &&
                  (source.availability !== undefined ||
                    source.enabled !== undefined ||
                    source.deviceId !== undefined) && (
                    <dl className="mt-2 grid gap-2">
                      <EntityFacts source={source} open={open} />
                    </dl>
                  )}
              </li>
            ))}
          </ul>
        </section>
      )}
      {children !== undefined && (
        <section className="border-gray-4 text-muted-foreground mt-[22px] grid gap-3 border-t pt-[18px]">
          {children}
        </section>
      )}
    </DetailsSurface>
  );
};
