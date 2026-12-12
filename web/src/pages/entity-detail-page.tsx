import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useParams } from "react-router-dom";

import { useBaseUrlVersion } from "../api/client.ts";
import { entityDetailOptions, reconcileEntity } from "../api/device-queries.ts";
import type { Entity } from "../api/types.ts";
import { Button } from "../components/button.tsx";
import { ErrorBox } from "../components/error-box.tsx";
import { PageHeader } from "../components/page-header.tsx";
import { RawJson } from "../components/raw-json.tsx";
import { Section } from "../components/section.tsx";
import { StatusChip } from "../components/status-chip.tsx";
import AvailabilityHistory from "../features/entities/availability-history.tsx";
import CommandHistory from "../features/entities/command-history.tsx";
import CommandPanel from "../features/entities/command-panel.tsx";
import EntityEventHistory from "../features/entities/entity-event-history.tsx";
import EntityFactsCard from "../features/entities/entity-facts-card.tsx";
import EntityStateHistory from "../features/entities/entity-state-history.tsx";
import NameEditor from "../features/naming/name-editor.tsx";

/** Supported Entity Event names from support.events.names with malformed values
    dropped. A non-empty result identifies an event-source Entity: it sources
    Entity Events and therefore declares no State and no command Operations. */
const eventSourceNames = (support?: Record<string, unknown>): string[] => {
  const names = (support?.events as { names?: unknown } | undefined)?.names;
  return Array.isArray(names)
    ? names.filter(
        (name): name is string => typeof name === "string" && name !== ""
      )
    : [];
};

const EntityHeader = ({
  data,
  entityId,
  loading,
  onRefresh,
}: {
  data: Entity | undefined;
  entityId: string;
  loading: boolean;
  onRefresh: () => void;
}) => (
  <PageHeader
    title={data?.name ?? "Entity"}
    description={
      <span className="text-label font-mono break-all">{entityId}</span>
    }
  >
    {data && (
      <StatusChip label="availability" status={data.availability.status} />
    )}
    {data && <StatusChip status={data.enabled ? "enabled" : "disabled"} />}
    <Button size="default" variant="outline" onClick={onRefresh}>
      Refresh
    </Button>
    {loading && (
      <span className="text-muted-foreground text-label">Loading…</span>
    )}
  </PageHeader>
);

/** The form resets when the server or Entity changes. Histories are keyed by Entity. */
const EntityDetailPage = () => {
  const { entityId = "" } = useParams();
  const baseVersion = useBaseUrlVersion();
  const client = useQueryClient();
  const detail = useQuery(entityDetailOptions(baseVersion, entityId));
  const { data: response, isFetching } = detail;
  const error = isFetching ? null : detail.error;
  const data = response?.entity;
  const eventNames = eventSourceNames(data?.support);
  const eventSource = eventNames.length > 0;

  return (
    <div>
      <EntityHeader
        data={data}
        entityId={entityId}
        loading={isFetching}
        onRefresh={() => {
          void detail.refetch({ cancelRefetch: false });
        }}
      />
      {error && <ErrorBox error={error} />}
      {error && data && (
        <output>Entity not refreshed. Showing the last result.</output>
      )}
      {data && (
        <>
          <NameEditor
            objectId={entityId}
            kind="entity"
            metadata={data}
            onUpdated={(metadata) => {
              void reconcileEntity(
                client,
                baseVersion,
                entityId,
                data.device_id,
                metadata
              );
            }}
          />
          <div
            key={`${entityId}:${baseVersion}`}
            className="mt-3 grid gap-3 lg:grid-cols-2"
          >
            <EntityFactsCard data={data} entityId={entityId} />
            <CommandPanel
              data={data}
              entityId={entityId}
              eventNames={eventNames}
            />
          </div>

          {eventSource ? (
            <Section title="Entity events">
              <EntityEventHistory
                key={entityId}
                entityId={entityId}
                supportedNames={eventNames}
              />
            </Section>
          ) : (
            <Section title="Command history">
              <CommandHistory key={entityId} entityId={entityId} />
            </Section>
          )}

          <Section title="Availability history">
            <AvailabilityHistory key={entityId} entityId={entityId} />
          </Section>

          {!eventSource && (
            <Section title="State history">
              <EntityStateHistory
                key={entityId}
                entityId={entityId}
                entityType={data.type}
                support={data.support}
                quantities={data.quantities}
              />
            </Section>
          )}

          <Section title="Support">
            <RawJson value={data.support} title="support JSON" />
          </Section>

          <RawJson value={response?.raw} title="Raw entity JSON" />
        </>
      )}
    </div>
  );
};

export default EntityDetailPage;
