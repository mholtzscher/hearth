import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Link as RouterLink, useNavigate, useParams } from "react-router-dom";

import { useBaseUrlVersion } from "../api/client.ts";
import {
  deviceDetailOptions,
  deviceListOptions,
  reconcileDevice,
} from "../api/device-queries.ts";
import { formatEntityState } from "../api/entity-state";
import { Button } from "../components/button.tsx";
import { EmptyRow } from "../components/empty-row.tsx";
import { ErrorBox } from "../components/error-box.tsx";
import { linkClass } from "../components/link-styles.ts";
import { MonoId } from "../components/mono-id.tsx";
import { PageHeader } from "../components/page-header.tsx";
import { RawJson } from "../components/raw-json.tsx";
import { Section } from "../components/section.tsx";
import { StatusChip } from "../components/status-chip.tsx";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "../components/table.tsx";
import { forecastSummary } from "../features/entities/forecast-summary.ts";
import NameEditor from "../features/naming/name-editor.tsx";

export default function DevicesPage() {
  const baseVersion = useBaseUrlVersion();
  const [cursor, setCursor] = useState<string | undefined>(undefined);
  const [cursorServer, setCursorServer] = useState(baseVersion);
  // Cursors are scoped to one server: restart from the first page there.
  if (cursorServer !== baseVersion) {
    setCursorServer(baseVersion);
    setCursor(undefined);
  }
  const client = useQueryClient();
  const list = useQuery(deviceListOptions(baseVersion, cursor));
  const { data } = list;
  const listError = list.isFetching ? null : list.error;
  const { deviceId } = useParams();
  const navigate = useNavigate();
  const openDevice = (id: string) =>
    navigate(`/devices/${encodeURIComponent(id)}`);
  const selected = deviceId ?? null;
  const detail = useQuery(deviceDetailOptions(baseVersion, selected));
  const detailError = detail.isFetching ? null : detail.error;

  return (
    <div>
      <PageHeader title="Devices">
        <Button
          size="default"
          variant="outline"
          onClick={() =>
            Promise.all([
              list.refetch({ cancelRefetch: false }),
              selected ? detail.refetch({ cancelRefetch: false }) : undefined,
            ])
          }
        >
          Refresh
        </Button>
        {list.isFetching && (
          <span className="text-muted-foreground text-label">Loading…</span>
        )}
      </PageHeader>
      {listError && <ErrorBox error={listError} />}
      {listError && data && (
        <output>Devices not refreshed. Showing the last result.</output>
      )}
      {data && (
        <>
          <Table aria-label="Devices">
            <TableHeader>
              <TableRow>
                <TableHead>Name</TableHead>
                <TableHead>Kind</TableHead>
                <TableHead>Device id</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {data.items.length === 0 && (
                <EmptyRow colSpan={3} message="No devices." />
              )}
              {data.items.map((d) => (
                <TableRow
                  key={d.id}
                  className="cursor-pointer"
                  data-state={d.id === selected ? "selected" : undefined}
                  onClick={() => openDevice(d.id)}
                >
                  <TableCell className="font-medium">
                    <Button
                      variant="link"
                      className="h-auto rounded-none border-0 p-0 font-medium focus-visible:underline"
                      onClick={(event) => {
                        event.stopPropagation();
                        return openDevice(d.id);
                      }}
                    >
                      {d.name}
                    </Button>
                  </TableCell>
                  <TableCell>{d.kind}</TableCell>
                  <TableCell className="max-w-[22rem]">
                    <MonoId value={d.id} className="text-muted-foreground" />
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
          {data.next_cursor && (
            <Button
              size="default"
              variant="outline"
              className="mt-2"
              onClick={() => setCursor(data.next_cursor)}
            >
              Next page
            </Button>
          )}
        </>
      )}
      {selected && (
        <Section title="Device detail">
          {detail.isFetching && (
            <p className="text-muted-foreground text-label">Loading detail…</p>
          )}
          {detailError && <ErrorBox error={detailError} />}
          {detailError && detail.data && (
            <output>Device not refreshed. Showing the last result.</output>
          )}
          {detail.data && (
            <>
              <p className="text-label">
                <span className="font-medium">{detail.data.name}</span>{" "}
                <span className="text-muted-foreground text-label font-mono">
                  {selected} · kind={detail.data.kind}
                </span>
              </p>
              <NameEditor
                objectId={selected}
                kind="device"
                metadata={detail.data}
                onUpdated={(metadata) => {
                  void reconcileDevice(client, baseVersion, selected, metadata);
                }}
              />
              <Table className="mt-3" aria-label="Device Entities">
                <TableHeader>
                  <TableRow>
                    <TableHead>Entity</TableHead>
                    <TableHead>Entity id</TableHead>
                    <TableHead>Type</TableHead>
                    <TableHead>Enabled</TableHead>
                    <TableHead>Availability</TableHead>
                    <TableHead>State value</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {detail.data.entities.length === 0 && (
                    <EmptyRow
                      colSpan={6}
                      message="No entities on this device."
                    />
                  )}
                  {detail.data.entities.map((e) => (
                    <TableRow key={e.id}>
                      <TableCell className="font-medium">
                        <RouterLink
                          to={`/entities/${e.id}`}
                          className={linkClass}
                        >
                          {e.name}
                        </RouterLink>
                      </TableCell>
                      <TableCell className="max-w-[22rem]">
                        <MonoId
                          value={e.id}
                          className="text-muted-foreground"
                        />
                      </TableCell>
                      <TableCell className="text-label font-mono">
                        {e.type}
                      </TableCell>
                      <TableCell>{e.enabled ? "yes" : "no"}</TableCell>
                      <TableCell>
                        <StatusChip status={e.availability.status} />
                      </TableCell>
                      <TableCell className="text-label font-mono">
                        {e.state
                          ? (forecastSummary(e.type, e.state.value) ??
                            formatEntityState(e))
                          : "—"}
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
              <RawJson value={detail.data} title="Raw device detail JSON" />
            </>
          )}
        </Section>
      )}
    </div>
  );
}
