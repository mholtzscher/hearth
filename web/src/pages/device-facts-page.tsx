import { useQuery } from "@tanstack/react-query";
import { useCallback, useMemo, useState } from "react";

import { useBaseUrlVersion } from "../api/client.ts";
import {
  allDevicesOptions,
  allEntitiesOptions,
} from "../api/collection-queries.ts";
import {
  DEVICE_FACT_SNAPSHOT_LIMIT,
  DEVICE_FACT_STREAM,
  DEVICE_FACT_SUBJECT_FILTER,
} from "../api/device-facts.ts";
import type {
  EntityEventFactData,
  ObservationFactData,
} from "../api/device-facts.ts";
import { Button } from "../components/button.tsx";
import { ErrorBox } from "../components/error-box.tsx";
import { PageHeader } from "../components/page-header.tsx";
import { Section } from "../components/section.tsx";
import { StatusChip } from "../components/status-chip.tsx";
import { FactDetail } from "../features/device-facts/fact-detail.tsx";
import { FactFilters } from "../features/device-facts/fact-filters.tsx";
import type {
  FamilyFilter,
  DispositionFilter,
} from "../features/device-facts/fact-filters.tsx";
import {
  entityUnit,
  snapshotChipText,
  snapshotTone,
} from "../features/device-facts/fact-formatting.ts";
import type { EntityEnrichment } from "../features/device-facts/fact-rows.ts";
import { mergeFactRows } from "../features/device-facts/fact-rows.ts";
import {
  FactSummary,
  FactsTable,
} from "../features/device-facts/facts-table.tsx";
import { LiveSection } from "../features/device-facts/live-section.tsx";
import { useFactSnapshot } from "../features/device-facts/use-fact-snapshot.ts";
import { useLiveFacts } from "../features/device-facts/use-live-facts.ts";

const DEFAULT_ROW_CAP = 50;

export default function DeviceFactsPage() {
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
  const version = useBaseUrlVersion();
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

  const {
    liveFacts,
    liveState,
    liveError,
    liveConsumer,
    liveDelivered,
    liveMalformed,
    frozenAt,
    setLiveEnabled,
    clearLiveFacts,
  } = useLiveFacts();
  const {
    snapshotFacts,
    snapshotState,
    snapshotMeta,
    snapshotError,
    refreshSnapshot,
  } = useFactSnapshot();

  const handleRefresh = () => {
    refreshSnapshot();
    return Promise.all([
      entities.refetch({ cancelRefetch: false }),
      devices.refetch({ cancelRefetch: false }),
    ]);
  };

  const rows = useMemo(
    () => mergeFactRows(snapshotFacts, liveFacts),
    [snapshotFacts, liveFacts]
  );

  const filtered = useMemo(() => {
    const needle = textFilter.trim().toLowerCase();
    return rows.filter((row) => {
      const { fact } = row;
      if (familyFilter === "observation" && fact.family !== "observation") {
        return false;
      }
      if (familyFilter === "entity-event" && fact.family !== "entity-event") {
        return false;
      }
      if (dispositionFilter !== "all") {
        if (fact.family !== "observation") {
          return false;
        }
        if (
          (fact.data as ObservationFactData).disposition !== dispositionFilter
        ) {
          return false;
        }
      }
      if (!needle) {
        return true;
      }
      const enrichment = enrichmentFor(fact.entityId);
      const haystack = [
        enrichment?.name ?? "",
        enrichment?.deviceName ?? "",
        fact.entityId,
        fact.id,
        fact.envelope.causation_id,
        fact.family === "entity-event"
          ? (fact.data as EntityEventFactData).event_id
          : "",
        fact.family === "entity-event"
          ? (fact.data as EntityEventFactData).name
          : "",
        fact.subject,
      ]
        .join(" ")
        .toLowerCase();
      return haystack.includes(needle);
    });
  }, [rows, familyFilter, dispositionFilter, textFilter, enrichmentFor]);

  const display = filtered.slice(0, rowCap);
  const selectedRow = selectedId
    ? (rows.find((row) => row.fact.id === selectedId) ?? null)
    : null;
  const duplicateCount = rows.filter(
    (row) => row.fromSnapshot && row.fromLive
  ).length;

  const clearFilters = () => {
    setFamilyFilter("all");
    setDispositionFilter("all");
    setTextFilter("");
  };

  const selectFamily = (value: FamilyFilter) => {
    setFamilyFilter(value);
    // Entity Events carry no disposition; keep the control honest.
    if (value === "entity-event") {
      setDispositionFilter("all");
    }
  };

  return (
    <div>
      <PageHeader
        title="Device facts"
        description={
          <>
            Facts published by Core into{" "}
            <code className="font-mono">{DEVICE_FACT_STREAM}</code> (subject
            filter{" "}
            <code className="font-mono">{DEVICE_FACT_SUBJECT_FILTER}</code>),
            newest first. The snapshot is a bounded retained read of at most{" "}
            {DEVICE_FACT_SNAPSHOT_LIMIT} facts and live is off by default.
          </>
        }
      >
        <Button
          size="default"
          variant="outline"
          disabled={snapshotState === "reading"}
          onClick={handleRefresh}
        >
          Refresh snapshot
        </Button>
        <StatusChip
          label="snapshot"
          status={snapshotChipText(
            snapshotState,
            snapshotMeta,
            snapshotFacts.length
          )}
          tone={snapshotTone(snapshotState)}
        />
      </PageHeader>
      {snapshotError && <ErrorBox error={snapshotError} />}

      <LiveSection
        liveState={liveState}
        liveConsumer={liveConsumer}
        frozenAt={frozenAt}
        liveCount={liveFacts.length}
        delivered={liveDelivered}
        malformed={liveMalformed}
        error={liveError}
        onEnabledChange={setLiveEnabled}
        onClear={clearLiveFacts}
      />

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
        read API; the fact payload and subject carry only the canonical entity
        id.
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
        duplicateCount={duplicateCount}
        malformedCount={snapshotMeta?.malformed ?? 0}
      />

      <FactsTable
        display={display}
        rowsLength={rows.length}
        selectedId={selectedId}
        snapshotState={snapshotState}
        enrichmentFor={enrichmentFor}
        onSelect={setSelectedId}
      />

      <Section title="Fact detail">
        {selectedRow ? (
          <FactDetail
            row={selectedRow}
            enrichment={enrichmentFor(selectedRow.fact.entityId)}
            snapshotReadAt={snapshotMeta?.readAt ?? null}
          />
        ) : (
          <p className="text-muted-foreground text-label">
            {selectedId
              ? "The selected fact is no longer in the buffer: it was trimmed by the row cap, or it was a live arrival that was cleared. Select another row."
              : "Select a fact row to inspect its envelope, source timing, value, subject, broker metadata and raw JSON."}
          </p>
        )}
      </Section>
    </div>
  );
}
