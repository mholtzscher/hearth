import type { ReactNode } from "react";

import { DEVICE_FACT_STREAM } from "../../api/device-facts.ts";
import type {
  DeviceFact,
  EntityEventFactData,
  ObservationFactData,
} from "../../api/device-facts.ts";
import { Facts } from "../../components/facts.tsx";
import { JsonCode } from "../../components/json-code.tsx";
import { RawJson } from "../../components/raw-json.tsx";
import { Section } from "../../components/section.tsx";
import { StatusChip } from "../../components/status-chip.tsx";
import {
  deltaLabel,
  renderObservationValue,
  familyTone,
} from "./fact-formatting.ts";
import type { EntityEnrichment, FactRow } from "./fact-rows.ts";

const deliveredByLabel = (row: FactRow): string => {
  if (row.fromSnapshot && row.fromLive) {
    return "snapshot + live (same fct_ id, collapsed)";
  }
  if (row.fromLive) {
    return "live (ephemeral DeliverNew tail)";
  }
  return "snapshot (bounded retained read)";
};

const dispositionLabel = (data: ObservationFactData): string => {
  const suffix =
    data.disposition === "applied"
      ? " (State moved)"
      : " (same value as the previous accepted Observation)";
  return `${data.disposition}${suffix}`;
};

const FactWarnings = ({ warnings }: { warnings: string[] }) => {
  if (warnings.length === 0) {
    return null;
  }
  return (
    <div
      role="alert"
      className="border-warning/35 bg-warning/10 text-warning text-label mt-2 rounded-md border px-3 py-2"
    >
      <span className="font-medium">
        Contract mismatch{warnings.length > 1 ? "es" : ""}:
      </span>
      <ul className="mt-1 list-disc ps-5">
        {warnings.map((warning) => (
          <li key={warning}>{warning}</li>
        ))}
      </ul>
    </div>
  );
};

const ObservationTiming = ({
  data,
  emittedAt,
}: {
  data: ObservationFactData;
  emittedAt: string;
}) => (
  <Section title="Source timing">
    <Facts
      rows={[
        ["source_updated_at", data.source_updated_at ?? "absent on this fact"],
        ["adapter_received_at", data.adapter_received_at],
        ["observed_at", data.observed_at],
        [
          "adapter_received → emitted",
          deltaLabel(data.adapter_received_at, emittedAt),
        ],
        ["observed → emitted", deltaLabel(data.observed_at, emittedAt)],
      ]}
    />
  </Section>
);

const EntityEventTiming = ({
  data,
  emittedAt,
}: {
  data: EntityEventFactData;
  emittedAt: string;
}) => (
  <Section title="Source timing">
    <Facts
      rows={[
        ["reported_at", `${data.reported_at} (SDK reported time)`],
        ["received_at", `${data.received_at} (Core receive time)`],
        [
          "recorded_at",
          `${data.recorded_at} (Core first-record time; reused as emitted_at)`,
        ],
        ["reported → received", deltaLabel(data.reported_at, data.received_at)],
        ["received → emitted", deltaLabel(data.received_at, emittedAt)],
      ]}
    />
  </Section>
);

const ObservationValueSection = ({
  data,
  enrichment,
}: {
  data: ObservationFactData;
  enrichment: EntityEnrichment | null;
}) => (
  <Section title="Normalized value">
    <Facts
      rows={[
        ["Disposition", dispositionLabel(data)],
        [
          "Rendered",
          renderObservationValue(
            data.value,
            enrichment?.type,
            enrichment?.unit
          ),
        ],
        ["Entity type", enrichment?.type ?? "unknown (no enrichment)"],
        ["Entity id", data.entity_id],
      ]}
    />
    <JsonCode code={JSON.stringify(data.value ?? null, null, 2)} />
  </Section>
);

const EntityEventSection = ({
  data,
  enrichment,
}: {
  data: EntityEventFactData;
  enrichment: EntityEnrichment | null;
}) => (
  <Section title="Entity event">
    <Facts
      rows={[
        [
          "Name",
          `${data.name} (supported name on an event-source Entity; no State, no Command link)`,
        ],
        ["Entity type", enrichment?.type ?? "unknown (no enrichment)"],
        ["Event id", data.event_id],
        ["Entity id", data.entity_id],
      ]}
    />
  </Section>
);

const EnvelopeSection = ({ fact }: { fact: DeviceFact }) => {
  const causationTarget =
    fact.family === "observation" ? "Observation" : "Entity Event";
  return (
    <Section title="Envelope">
      <Facts
        rows={[
          [
            "Fact id",
            `${fact.envelope.id} (stable identity, published as Nats-Msg-Id)`,
          ],
          ["Schema", fact.envelope.schema],
          ["Emitted (Core commit)", fact.envelope.emitted_at],
          ["Correlation id", fact.envelope.correlation_id],
          [
            "Causation id",
            `${fact.envelope.causation_id} (durable ${causationTarget})`,
          ],
          ["Nats-Msg-Id header", fact.msgIdHeader ?? "absent"],
        ]}
      />
    </Section>
  );
};

const MetadataSection = ({ rows }: { rows: [string, ReactNode][] }) => (
  <Section title="Subject and broker metadata">
    <Facts rows={rows} />
  </Section>
);

const RawFactSection = ({ row }: { row: FactRow }) => (
  <Section title="Raw fact JSON">
    <p className="text-muted-foreground text-label">
      The published payload as decoded from the wire: every field the publisher
      sent, including any the typed envelope above does not model,
      pretty-printed for display only. Stream sequence, consumer and delivery
      time above are broker- and page-side metadata, not payload fields.
    </p>
    <JsonCode code={JSON.stringify(row.fact.rawPayload, null, 2)} />
    <RawJson value={row} title="Raw delivery record JSON" />
  </Section>
);

export const FactDetail = ({
  row,
  enrichment,
  snapshotReadAt,
}: {
  row: FactRow;
  enrichment: EntityEnrichment | null;
  snapshotReadAt: string | null;
}) => {
  const { fact } = row;
  const headers = Object.keys(fact.headers);
  const metadataRows: [string, ReactNode][] = [
    ["Subject", fact.subject],
    ["Stream", DEVICE_FACT_STREAM],
    ["Stream sequence", String(fact.streamSequence)],
    ["Broker stored", fact.brokerStoredAt || "unknown"],
    ["Delivered by", deliveredByLabel(row)],
    ["Consumer", `${fact.consumer} (ephemeral)`],
    ["Delivery count", String(fact.deliveryCount)],
    ["Delivered at", `${fact.deliveredAt} (this page's receive time)`],
  ];
  if (row.fromSnapshot && snapshotReadAt) {
    metadataRows.push(["Snapshot read", snapshotReadAt]);
  }
  metadataRows.push([
    "Published headers",
    headers.length > 0 ? (
      <span key="published-headers" className="whitespace-pre-wrap">
        {headers
          .map((key) => `${key}: ${fact.headers[key].join(", ")}`)
          .join("\n")}
      </span>
    ) : (
      "none"
    ),
  ]);

  return (
    <div>
      <div className="flex flex-wrap items-baseline gap-2">
        <StatusChip
          status={`${fact.family}.${fact.variant}`}
          tone={familyTone(fact.family)}
        />
        {enrichment && (
          <span className="text-label">
            {enrichment.deviceName ? `${enrichment.deviceName} · ` : ""}
            {enrichment.name}
          </span>
        )}
        <span className="text-muted-foreground text-label font-mono">
          {fact.id}
        </span>
      </div>

      <FactWarnings warnings={fact.warnings} />

      <EnvelopeSection fact={fact} />

      {fact.family === "observation" ? (
        <ObservationTiming
          data={fact.data as ObservationFactData}
          emittedAt={fact.envelope.emitted_at}
        />
      ) : (
        <EntityEventTiming
          data={fact.data as EntityEventFactData}
          emittedAt={fact.envelope.emitted_at}
        />
      )}

      {fact.family === "observation" ? (
        <ObservationValueSection
          data={fact.data as ObservationFactData}
          enrichment={enrichment}
        />
      ) : (
        <EntityEventSection
          data={fact.data as EntityEventFactData}
          enrichment={enrichment}
        />
      )}

      <MetadataSection rows={metadataRows} />
      <RawFactSection row={row} />
    </div>
  );
};
