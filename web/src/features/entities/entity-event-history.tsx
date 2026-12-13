import { useQuery } from "@tanstack/react-query";
import { useState } from "react";

import { useBaseUrlVersion } from "../../api/client.ts";
import { eventOptions } from "../../api/device-queries.ts";
import { Button } from "../../components/button.tsx";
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

/** Entity Event history for one event-source Entity: newest-first reports with
    refresh and cursor paging. Owns its request, so a scope change remounts into
    an empty cursor. */
const EntityEventHistory = ({
  entityId,
  supportedNames,
}: {
  entityId: string;
  supportedNames: string[];
}) => {
  const baseVersion = useBaseUrlVersion();
  return (
    <EventHistoryScope
      key={`${entityId}|${baseVersion}`}
      entityId={entityId}
      supportedNames={supportedNames}
    />
  );
};

const EventHistoryScope = ({
  entityId,
  supportedNames,
}: {
  entityId: string;
  supportedNames: string[];
}) => {
  const [cursor, setCursor] = useState<string | undefined>(undefined);
  const [nonce, setNonce] = useState(0);
  const baseVersion = useBaseUrlVersion();
  const history = useQuery(eventOptions(baseVersion, entityId, nonce, cursor));
  const { data, isFetching } = history;
  const error = isFetching ? null : history.error;
  const latest = () => {
    if (cursor) {
      setCursor(undefined);
      setNonce((current) => current + 1);
      return;
    }
    return history.refetch({ cancelRefetch: false });
  };

  return (
    <div>
      <Button size="default" variant="outline" onClick={latest}>
        Latest / Refresh history
      </Button>
      <p className="text-muted-foreground text-label mt-1.5">
        Newer events appear after refreshing. Older entries may expire while
        paging.
      </p>
      {isFetching && (
        <span className="text-muted-foreground text-label mt-1.5 block">
          Loading…
        </span>
      )}
      {error && <ErrorBox error={error} />}
      {error && data && (
        <output>History not refreshed. Showing the last result.</output>
      )}
      {data && (
        <>
          {data.items.length === 0 ? (
            <p className="text-muted-foreground text-label mt-3">
              No Entity Events are recorded.
              {supportedNames.length > 0 &&
                ` Supported event names: ${supportedNames.join(", ")}.`}
            </p>
          ) : (
            <Table className="mt-3" aria-label="Entity events">
              <TableHeader>
                <TableRow>
                  <TableHead>Event</TableHead>
                  <TableHead>Disposition</TableHead>
                  <TableHead>Rejection</TableHead>
                  <TableHead>Event ID</TableHead>
                  <TableHead>SDK emitted</TableHead>
                  <TableHead>Broker received</TableHead>
                  <TableHead>Core recorded</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {data.items.map((entry) => (
                  <TableRow key={entry.event_id}>
                    <TableCell>{entry.name}</TableCell>
                    <TableCell>
                      <StatusChip
                        status={entry.disposition}
                        tone={
                          entry.disposition === "accepted"
                            ? "success"
                            : undefined
                        }
                      />
                    </TableCell>
                    <TableCell className="text-label font-mono">
                      {entry.rejection_code ?? "—"}
                    </TableCell>
                    <TableCell className="max-w-[16rem]">
                      <MonoId
                        value={entry.event_id}
                        className="text-muted-foreground"
                      />
                    </TableCell>
                    <TableCell className="text-muted-foreground text-label font-mono">
                      {entry.emitted_at}
                    </TableCell>
                    <TableCell className="text-muted-foreground text-label font-mono">
                      {entry.received_at}
                    </TableCell>
                    <TableCell className="text-muted-foreground text-label font-mono">
                      {entry.recorded_at}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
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
    </div>
  );
};

export default EntityEventHistory;
