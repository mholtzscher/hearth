import { useQuery } from "@tanstack/react-query";
import { useCallback, useMemo, useState } from "react";

import { useBaseUrlVersion } from "../api/client.ts";
import {
  allDevicesOptions,
  allEntitiesOptions,
} from "../api/collection-queries.ts";
import { PageHeader } from "../components/page-header.tsx";
import { Section } from "../components/section.tsx";
import { FactDetail } from "../features/device-facts/fact-detail.tsx";
import { FactFilters } from "../features/device-facts/fact-filters.tsx";
import type {
  FamilyFilter,
  DispositionFilter,
} from "../features/device-facts/fact-filters.tsx";
import { entityUnit } from "../features/device-facts/fact-formatting.ts";
import type { EntityEnrichment } from "../features/device-facts/fact-rows.ts";
import {
  FactSummary,
  FactsTable,
} from "../features/device-facts/facts-table.tsx";
import { LiveSection } from "../features/device-facts/live-section.tsx";
import { useLiveFacts } from "../features/device-facts/use-live-facts.ts";

const DEFAULT_ROW_CAP = 50;

const DeviceFactsSession = ({ version }: { version: number }) => {
  const [familyFilter, setFamilyFilter] = useState<FamilyFilter>("all");
  const [dispositionFilter, setDispositionFilter] =
    useState<DispositionFilter>("all");
  const [textFilter, setTextFilter] = useState("");
  const [rowCap, setRowCap] = useState<number>(DEFAULT_ROW_CAP);
  const [selectedId, setSelectedId] = useState<string | null>(null);

  // Enrichment is dashboard-only and may fail: the fact payload carries the
  // canonical entity id and nothing else, so unresolved rows stay truthful.
  // Both reads must be complete, not one bounded page: an entity or device that
  // landed on a later page would otherwise render as "(unresolved entity)" and
  // lose its name. fetchAllCollectionPages follows next_cursor to the end and
  // fails loudly rather than returning a partial map.
  const entities = useQuery(allEntitiesOptions(version));
  const devices = useQuery(allDevicesOptions(version));
  const entityById = useMemo(
    () =>
      new Map(
        (entities.data?.items ?? []).map((entity) => [entity.id, entity])
      ),
    [entities.data]
  );
  const deviceById = useMemo(
    () =>
      new Map((devices.data?.items ?? []).map((device) => [device.id, device])),
    [devices.data]
  );

  const enrichmentFor = useCallback(
    (entityId: string): EntityEnrichment | null => {
      const entity = entityById.get(entityId);
      if (!entity) {
        return null;
      }
      const device = deviceById.get(entity.device_id);
      return {
        name: entity.name,
        type: entity.type,
        deviceId: entity.device_id,
        deviceName: device?.name ?? "",
        unit: entityUnit(entity),
      };
    },
    [entityById, deviceById]
  );

  const feed = useLiveFacts();
  const { rows } = feed;
  const filtered = useMemo(() => {
    const needle = textFilter.trim().toLowerCase();
    return rows.filter((row) => {
      const { fact } = row;
      if (familyFilter !== "all" && fact.body.kind !== familyFilter) {
        return false;
      }
      if (
        dispositionFilter !== "all" &&
        (fact.body.kind !== "reading" ||
          fact.body.disposition !== dispositionFilter)
      ) {
        return false;
      }
      if (!needle) {
        return true;
      }
      const enrichment = enrichmentFor(fact.entity_id);
      const haystack = [
        enrichment?.name ?? "",
        enrichment?.deviceName ?? "",
        fact.entity_id,
        fact.report_id,
        enrichment?.deviceId ?? "",
        fact.body.kind === "event" ? fact.body.name : "",
      ]
        .join(" ")
        .toLowerCase();
      return haystack.includes(needle);
    });
  }, [rows, familyFilter, dispositionFilter, textFilter, enrichmentFor]);

  const display = filtered.slice(0, rowCap);
  const selectedRow = selectedId
    ? (rows.find((row) => row.id === selectedId) ?? null)
    : null;
  const clearFilters = () => {
    setFamilyFilter("all");
    setDispositionFilter("all");
    setTextFilter("");
  };

  const selectFamily = (value: FamilyFilter) => {
    setFamilyFilter(value);
    // Entity Events carry no disposition; keep the control honest.
    if (value === "event") {
      setDispositionFilter("all");
    }
  };

  return (
    <div className="min-w-0">
      <PageHeader
        title="Device facts"
        description="Inspect readings and entity events received while this page is open."
      />
      <LiveSection {...feed} />
      <FactFilters
        familyFilter={familyFilter}
        dispositionFilter={dispositionFilter}
        textFilter={textFilter}
        rowCap={rowCap}
        onFamilyChange={selectFamily}
        onDispositionChange={setDispositionFilter}
        onTextChange={setTextFilter}
        onRowCapChange={setRowCap}
        onClear={clearFilters}
      />

      <p className="text-muted-foreground text-label mt-2">
        Entity, device and type names are dashboard enrichment from the devices
        read API; the fact payload carries only the canonical entity id.
        {((!entities.isFetching && entities.error) ||
          (!devices.isFetching && devices.error)) &&
          (entities.isRefetchError || devices.isRefetchError
            ? " Enrichment not refreshed. Some names may be out of date."
            : " Enrichment is unavailable right now, so rows show raw ids.")}
      </p>

      <FactSummary
        displayCount={display.length}
        filteredCount={filtered.length}
        rowCount={rows.length}
      />

      <FactsTable
        display={display}
        rowsLength={rows.length}
        selectedId={selectedId}
        enrichmentFor={enrichmentFor}
        onSelect={setSelectedId}
      />

      <Section title="Fact detail">
        {selectedRow ? (
          <FactDetail
            row={selectedRow}
            enrichment={enrichmentFor(selectedRow.fact.entity_id)}
          />
        ) : (
          <p className="text-muted-foreground text-label">
            {selectedId
              ? "The selected fact left the buffer. Select another row."
              : "Select a row to inspect its report, receipt time and raw JSON."}
          </p>
        )}
      </Section>
    </div>
  );
};

export default function DeviceFactsPage() {
  const version = useBaseUrlVersion();
  return <DeviceFactsSession version={version} key={version} />;
}
