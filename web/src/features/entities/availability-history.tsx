import { useQuery } from "@tanstack/react-query";
import { useState } from "react";

import { useBaseUrlVersion } from "../../api/client.ts";
import { availabilityOptions } from "../../api/device-queries.ts";
import { Button } from "../../components/button.tsx";
import { EmptyRow } from "../../components/empty-row.tsx";
import { ErrorBox } from "../../components/error-box.tsx";
import { StatusChip } from "../../components/status-chip.tsx";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "../../components/table.tsx";

const AvailabilityHistory = ({ entityId }: { entityId: string }) => {
  const baseVersion = useBaseUrlVersion();
  const [page, setPage] = useState<{ version: number; cursor?: string }>(
    () => ({ version: baseVersion })
  );
  const cursor = page.version === baseVersion ? page.cursor : undefined;
  const { data, error, isLoading, refetch } = useQuery(
    availabilityOptions(baseVersion, entityId, cursor)
  );
  if (isLoading) {
    return <p className="text-muted-foreground text-label">Loading…</p>;
  }
  if (error) {
    return (
      <>
        <ErrorBox error={error} />
        <Button size="default" variant="outline" onClick={() => refetch()}>
          Retry
        </Button>
      </>
    );
  }
  return (
    <>
      <Table aria-label="Availability history">
        <TableHeader>
          <TableRow>
            <TableHead>Status</TableHead>
            <TableHead>Source</TableHead>
            <TableHead>Reason</TableHead>
            <TableHead>Observed at</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {(data?.items ?? []).length === 0 && (
            <EmptyRow
              colSpan={4}
              message="No availability transitions recorded."
            />
          )}
          {data?.items.map((transition, index) => (
            <TableRow key={index}>
              <TableCell>
                <StatusChip status={transition.status} />
              </TableCell>
              <TableCell>{transition.source}</TableCell>
              <TableCell className="text-label font-mono">
                {transition.reason?.code ?? "—"}
              </TableCell>
              <TableCell className="text-muted-foreground text-label font-mono">
                {transition.observed_at}
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
      {data?.next_cursor && (
        <Button
          size="default"
          variant="outline"
          className="mt-2"
          onClick={() =>
            setPage({ version: baseVersion, cursor: data.next_cursor })
          }
        >
          Next page
        </Button>
      )}
    </>
  );
};

export default AvailabilityHistory;
