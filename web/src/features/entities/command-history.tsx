import { useQuery } from "@tanstack/react-query";
import { useState } from "react";

import { useBaseUrlVersion } from "../../api/client.ts";
import { commandOptions } from "../../api/device-queries.ts";
import { Button } from "../../components/button.tsx";
import { EmptyRow } from "../../components/empty-row.tsx";
import { ErrorBox } from "../../components/error-box.tsx";
import { MonoId } from "../../components/mono-id.tsx";
import { StatusChip } from "../../components/status-chip.tsx";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "../../components/table.tsx";

const CommandHistory = ({ entityId }: { entityId: string }) => {
  const baseVersion = useBaseUrlVersion();
  const [page, setPage] = useState<{ version: number; cursor?: string }>(
    () => ({ version: baseVersion })
  );
  const cursor = page.version === baseVersion ? page.cursor : undefined;
  const history = useQuery(commandOptions(baseVersion, entityId, cursor));
  const { data, isFetching } = history;
  const error = isFetching ? null : history.error;
  return (
    <div>
      <div className="flex items-center gap-2">
        <Button
          size="default"
          variant="outline"
          onClick={() => {
            if (cursor) {
              setPage({ version: baseVersion });
              return;
            }
            return history.refetch({ cancelRefetch: false });
          }}
        >
          Refresh history
        </Button>
        {isFetching && (
          <span className="text-muted-foreground text-label">Loading…</span>
        )}
      </div>
      {error && <ErrorBox error={error} />}
      {error && data && (
        <output>Command history not refreshed. Showing the last result.</output>
      )}
      {data && (
        <>
          <Table className="mt-3" aria-label="Command history">
            <TableHeader>
              <TableRow>
                <TableHead>Command id</TableHead>
                <TableHead>Operation</TableHead>
                <TableHead>Params</TableHead>
                <TableHead>Status</TableHead>
                <TableHead>Failure</TableHead>
                <TableHead>Requested</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {data.items.length === 0 && (
                <EmptyRow colSpan={6} message="No commands sent yet." />
              )}
              {data.items.map((command) => (
                <TableRow key={command.id}>
                  <TableCell className="max-w-[16rem]">
                    <MonoId
                      value={command.id}
                      className="text-muted-foreground"
                    />
                  </TableCell>
                  <TableCell>{command.operation}</TableCell>
                  <TableCell className="text-label font-mono">
                    {JSON.stringify(command.parameters)}
                  </TableCell>
                  <TableCell>
                    <StatusChip status={command.status} />
                  </TableCell>
                  <TableCell className="text-label font-mono">
                    {command.failure_code ?? "—"}
                  </TableCell>
                  <TableCell className="text-muted-foreground text-label font-mono">
                    {command.requested_at}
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
              onClick={() =>
                setPage({ version: baseVersion, cursor: data.next_cursor })
              }
            >
              Next page
            </Button>
          )}
        </>
      )}
    </div>
  );
};

export default CommandHistory;
