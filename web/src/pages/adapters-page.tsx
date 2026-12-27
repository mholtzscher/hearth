import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import type { ReactNode } from "react";
import { z } from "zod";

import { apiFetch, useBaseUrlVersion } from "../api/client.ts";
import { coreRead } from "../api/core-read.ts";
import type { Adapter, Collection, HealthTransition } from "../api/types.ts";
import { Button } from "../components/button.tsx";
import { Card } from "../components/card.tsx";
import { EmptyRow } from "../components/empty-row.tsx";
import { ErrorBox } from "../components/error-box.tsx";
import { Facts } from "../components/facts.tsx";
import { Input } from "../components/input.tsx";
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

const healthFields = {
  status: z.string(),
  source: z.string(),
  reason: z.looseObject({ code: z.string() }).optional(),
};
const adapter = z.looseObject({
  id: z.string(),
  health: z.looseObject({
    ...healthFields,
    since: z.string(),
    evidence_at: z.string(),
    runtime: z
      .looseObject({
        id: z.string(),
        status: z.string(),
        software_name: z.string(),
        software_version: z.string(),
        claimed_at: z.string(),
      })
      .optional(),
  }),
});
const adapterList = z.looseObject({
  items: z.array(adapter),
  next_cursor: z
    .string()
    .nullish()
    .transform((cursor) => cursor ?? undefined),
});
const history = adapterList.extend({
  items: z.array(z.looseObject({ ...healthFields, observed_at: z.string() })),
});

interface AdapterSelection {
  adapterId: string;
}

const AdapterHealthHistory = ({ adapterId }: AdapterSelection) => {
  const baseVersion = useBaseUrlVersion();
  const [cursor, setCursor] = useState<string | undefined>(undefined);
  const { data, error, isLoading, isFetching, refetch } = useQuery({
    queryKey: [
      "core",
      baseVersion,
      "adapters",
      "health",
      adapterId,
      { limit: 50, cursor: cursor ?? null },
    ],
    queryFn: coreRead((signal) =>
      apiFetch<Collection<HealthTransition>>(
        `/v1/adapters/${adapterId}/health/history?limit=50${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ""}`,
        { signal },
        (text) => history.parse(JSON.parse(text))
      )
    ),
  });
  if (isLoading) {
    return <p className="text-muted-foreground text-label">Loading history…</p>;
  }
  const warning = !isFetching && error && (
    <>
      <ErrorBox error={error} />
      {data && (
        <output>Health history not refreshed. Showing the last result.</output>
      )}
      <Button
        variant="outline"
        onClick={() => refetch({ cancelRefetch: false })}
      >
        Retry health history
      </Button>
    </>
  );
  if (!data) {
    return warning;
  }
  return (
    <>
      {warning}
      <Table aria-label="Adapter health history">
        <TableHeader>
          <TableRow>
            <TableHead>Status</TableHead>
            <TableHead>Source</TableHead>
            <TableHead>Reason</TableHead>
            <TableHead>Observed at</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {data.items.length === 0 && (
            <EmptyRow colSpan={4} message="No health transitions recorded." />
          )}
          {data.items.map((t, i) => (
            <TableRow key={i}>
              <TableCell>
                <StatusChip status={t.status} />
              </TableCell>
              <TableCell>{t.source}</TableCell>
              <TableCell className="text-label font-mono">
                {t.reason?.code ?? "—"}
              </TableCell>
              <TableCell className="text-muted-foreground text-label font-mono">
                {t.observed_at}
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
  );
};

const AdapterDetail = ({ adapterId }: AdapterSelection) => {
  const version = useBaseUrlVersion();
  const { data, error, isLoading, isFetching, refetch } = useQuery({
    queryKey: ["core", version, "adapters", "detail", adapterId],
    queryFn: coreRead((signal) =>
      apiFetch<Adapter>(`/v1/adapters/${adapterId}`, { signal }, (text) =>
        adapter.parse(JSON.parse(text))
      )
    ),
  });
  if (isLoading) {
    return <p className="text-muted-foreground text-label">Loading…</p>;
  }
  const warning = !isFetching && error && (
    <>
      <ErrorBox error={error} />
      {data && (
        <output>Adapter details not refreshed. Showing the last result.</output>
      )}
      <Button
        variant="outline"
        onClick={() => refetch({ cancelRefetch: false })}
      >
        Retry adapter details
      </Button>
    </>
  );
  if (!data) {
    return warning;
  }
  return (
    <Card className="mt-3" size="compact">
      {warning}
      <div className="flex items-center gap-2">
        <span className="font-medium">{data.id}</span>
        <StatusChip label="health" status={data.health.status} />
      </div>
      <Facts
        rows={[
          ["Source", data.health.source],
          ["Since", data.health.since],
          ["Evidence at", data.health.evidence_at],
          ...(data.health.reason
            ? [["Reason", data.health.reason.code] as [string, ReactNode]]
            : []),
          ...(data.health.runtime
            ? [
                ["Runtime", data.health.runtime.id] as [string, ReactNode],
                [
                  "Software",
                  `${data.health.runtime.software_name} ${data.health.runtime.software_version}`,
                ] as [string, ReactNode],
                ["Status", data.health.runtime.status] as [string, ReactNode],
                ["Activated", data.health.runtime.claimed_at] as [
                  string,
                  ReactNode,
                ],
              ]
            : []),
        ]}
      />
      <Section title="Health history">
        <AdapterHealthHistory adapterId={adapterId} />
      </Section>
      <RawJson value={data} />
    </Card>
  );
};

const AdaptersPage = () => {
  const baseVersion = useBaseUrlVersion();
  const [cursor, setCursor] = useState<string | undefined>(undefined);
  const [cursorServer, setCursorServer] = useState(baseVersion);
  const [selected, setSelected] = useState("");
  const [filter, setFilter] = useState("");
  const queryClient = useQueryClient();
  // Cursors are scoped to one server: restart from the first page there.
  if (cursorServer !== baseVersion) {
    setCursorServer(baseVersion);
    setSelected("");
    setCursor(undefined);
  }
  const result = useQuery({
    queryKey: [
      "core",
      baseVersion,
      "adapters",
      "list",
      { limit: 50, cursor: cursor ?? null },
    ],
    queryFn: coreRead((signal) =>
      apiFetch<Collection<Adapter>>(
        `/v1/adapters?limit=50${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ""}`,
        { signal },
        (text) => adapterList.parse(JSON.parse(text))
      )
    ),
  });
  const { data, isFetching: loading } = result;
  const error = loading ? null : result.error;
  const items = (data?.items ?? []).filter(
    (a) => !filter || a.id.includes(filter)
  );

  return (
    <div>
      <PageHeader title="Adapters">
        <Input
          aria-label="Filter by adapter id"
          placeholder="Filter by id…"
          className="w-56"
          value={filter}
          onChange={(e) => setFilter(e.target.value)}
        />
        <Button
          size="default"
          variant="outline"
          onClick={() =>
            queryClient.refetchQueries(
              { queryKey: ["core", baseVersion, "adapters"], type: "active" },
              { cancelRefetch: false }
            )
          }
        >
          Refresh
        </Button>
        <Button
          size="default"
          variant="ghost"
          onClick={() => {
            setSelected("");
            setCursor(undefined);
          }}
        >
          Reset
        </Button>
        {loading && (
          <span className="text-muted-foreground text-label">Loading…</span>
        )}
      </PageHeader>
      {error && <ErrorBox error={error} />}
      {error && data && (
        <output>Adapters not refreshed. Showing the last result.</output>
      )}
      {data && (
        <>
          <Table aria-label="Adapters">
            <TableHeader>
              <TableRow>
                <TableHead>ID</TableHead>
                <TableHead>Health</TableHead>
                <TableHead>Source</TableHead>
                <TableHead>Reason</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {items.length === 0 && (
                <EmptyRow colSpan={4} message="No adapters match." />
              )}
              {items.map((a) => (
                <TableRow
                  key={a.id}
                  className="cursor-pointer"
                  data-state={a.id === selected ? "selected" : undefined}
                  onClick={() => setSelected(a.id)}
                >
                  <TableCell className="font-medium">
                    <Button
                      variant="link"
                      className="h-auto rounded-none border-0 p-0 font-medium focus-visible:underline"
                      onClick={(event) => {
                        event.stopPropagation();
                        setSelected(a.id);
                      }}
                    >
                      {a.id}
                    </Button>
                  </TableCell>
                  <TableCell>
                    <StatusChip status={a.health.status} />
                  </TableCell>
                  <TableCell>{a.health.source}</TableCell>
                  <TableCell className="text-label font-mono">
                    {a.health.reason?.code ?? "—"}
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
          <RawJson value={data} title="Raw list JSON" headingLevel={2} />
        </>
      )}
      {selected && <AdapterDetail key={selected} adapterId={selected} />}
    </div>
  );
};

export default AdaptersPage;
