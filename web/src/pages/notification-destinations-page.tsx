import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { Link } from "react-router-dom";

import { useBaseUrlVersion } from "../api/client.ts";
import { notificationsApi } from "../api/notifications.ts";
import { Button } from "../components/button.tsx";
import { EmptyRow } from "../components/empty-row.tsx";
import { ErrorBox } from "../components/error-box.tsx";
import { linkClass } from "../components/link-styles.ts";
import { PageHeader } from "../components/page-header.tsx";
import { StatusChip } from "../components/status-chip.tsx";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "../components/table.tsx";

export default function NotificationDestinationsPage() {
  const baseVersion = useBaseUrlVersion();
  const [cursor, setCursor] = useState("");
  const [cursorServer, setCursorServer] = useState(baseVersion);
  // Cursors are scoped to one server: restart from the first page there.
  if (cursorServer !== baseVersion) {
    setCursorServer(baseVersion);
    setCursor("");
  }
  const input = { cursor: cursor || null, limit: 50 } as const;
  const result = useQuery({
    queryKey: ["core", baseVersion, "notification-destinations", "list", input],
    queryFn: notificationsApi.destinations(input),
  });
  const { data, isFetching: loading, refetch } = result;
  const error = loading ? null : result.error;
  return (
    <div>
      <PageHeader
        title="Notification destinations"
        description="Select an adapter-registered destination to send a test message. Availability is current Core routing evidence, not a provider connection guarantee."
      >
        <Button
          variant="outline"
          size="default"
          onClick={async () => {
            setCursor("");
            if (!cursor) {
              await refetch({ cancelRefetch: false });
            }
          }}
        >
          Refresh destinations
        </Button>
        <Link to="/notifications" className={linkClass}>
          Notification history
        </Link>
      </PageHeader>
      {loading && <p>Loading…</p>}
      {error && <ErrorBox error={error} />}
      {error && data && (
        <output>Destinations not refreshed. Showing the last result.</output>
      )}
      {data && (
        <>
          <Table aria-label="Notification destinations">
            <TableHeader>
              <TableRow>
                <TableHead>Name</TableHead>
                <TableHead>Availability</TableHead>
                <TableHead>ID</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {data.items.length === 0 && (
                <EmptyRow
                  colSpan={3}
                  message="No notification destinations registered."
                />
              )}
              {data.items.map((d) => (
                <TableRow key={d.id}>
                  <TableCell>
                    <Link
                      className={linkClass}
                      to={`/notification-destinations/${d.id}`}
                    >
                      {d.name}
                    </Link>
                  </TableCell>
                  <TableCell>
                    <StatusChip
                      status={d.available ? "available" : "unavailable"}
                    />
                  </TableCell>
                  <TableCell className="text-label font-mono">{d.id}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
          {data.next_cursor && (
            <Button
              variant="outline"
              disabled={loading}
              onClick={() => setCursor(data.next_cursor ?? "")}
            >
              Next page
            </Button>
          )}
        </>
      )}
    </div>
  );
}
