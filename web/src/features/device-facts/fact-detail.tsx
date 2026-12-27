import { Facts } from "../../components/facts.tsx";
import { RawJson } from "../../components/raw-json.tsx";
import { renderObservationValue } from "./fact-formatting.ts";
import type { FactRow, EntityEnrichment } from "./fact-rows.ts";

export const FactDetail = ({
  row,
  enrichment,
}: {
  row: FactRow;
  enrichment: EntityEnrichment | null;
}) => {
  const { fact, segment } = row;
  const { body } = fact;
  const format = (value: unknown) =>
    renderObservationValue(value, enrichment?.type, enrichment?.unit);
  const rows: [string, string][] = [
    ["Report ID", fact.report_id],
    ["Received", fact.received_at],
    ["Segment", String(segment)],
    ["Process sequence", String(fact.sequence)],
    ["Entity ID", fact.entity_id],
  ];
  if (enrichment) {
    rows.push(
      ["Entity", enrichment.name],
      ["Type", enrichment.type],
      ["Device", enrichment.deviceName || enrichment.deviceId],
      ["Device ID", enrichment.deviceId]
    );
  }
  if (body.kind === "reading") {
    rows.push(
      ["Disposition", body.disposition],
      ["Value", format(body.value)],
      [
        "Previous value",
        body.previous_value === undefined
          ? "Absent"
          : format(body.previous_value),
      ]
    );
  } else {
    rows.push(["Entity event", body.name]);
  }
  return (
    <>
      <Facts rows={rows} />
      <RawJson value={fact} title="Raw fact JSON" />
    </>
  );
};
