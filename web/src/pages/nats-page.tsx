import { useQuery } from "@tanstack/react-query";
import { useCallback, useEffect, useRef, useState } from "react";
import { z } from "zod";

import { ApiError, decodeProblem, ReadFailure } from "../api/client.ts";
import type {
  NatsConnectionLease,
  NatsMessage,
  Subscription,
} from "../api/nats.ts";
import {
  acquireNatsConnection,
  decodeNatsMessage,
  getNatsWsUrl,
  setNatsWsUrl as persistNatsWsUrl,
} from "../api/nats.ts";
import { Button } from "../components/button.tsx";
import { Card } from "../components/card.tsx";
import { EmptyRow } from "../components/empty-row.tsx";
import { ErrorBox } from "../components/error-box.tsx";
import { Facts } from "../components/facts.tsx";
import { Input } from "../components/input.tsx";
import { JsonCode } from "../components/json-code.tsx";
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

const MAX_MESSAGES = 200;

/** Monitoring endpoints live on the vite proxy origin, never under the
    toolbar's hearthd base URL (hearthd serves no /nats-monitor routes). */
const monitorFetch = async <T,>(
  path: string,
  signal: AbortSignal,
  schema: z.ZodType<T>
): Promise<T> => {
  await Promise.resolve();
  signal.throwIfAborted();
  let res: Response;
  let text: string;
  try {
    res = await fetch(`/nats-monitor${path}`, { signal });
    text = await res.text();
  } catch (error) {
    signal.throwIfAborted();
    throw new ReadFailure("network", "Could not reach NATS monitoring.", error);
  }
  if (!res.ok) {
    throw new ApiError(res.status, decodeProblem(text, res.status));
  }
  try {
    return schema.parse(JSON.parse(text));
  } catch (error) {
    throw new ReadFailure(
      "invalid-response",
      "NATS monitoring returned an invalid response.",
      error
    );
  }
};

const SUBJECT_PRESETS = [
  { label: "all adapter traffic", subject: "hearth.v1.adapter.>" },
  { label: "claims", subject: "hearth.v1.adapter.*.claim" },
  { label: "heartbeats", subject: "hearth.v1.adapter.*.runtime.*.heartbeat" },
  { label: "registrations", subject: "hearth.v1.adapter.*.runtime.*.register" },
  {
    label: "observations",
    subject: "hearth.v1.adapter.*.runtime.*.observation.*",
  },
  { label: "commands", subject: "hearth.v1.adapter.*.runtime.*.command.*.*" },
  {
    label: "availability",
    subject: "hearth.v1.adapter.*.runtime.*.availability",
  },
];

const LiveMessages = () => {
  const [wsUrl, setWsUrl] = useState(getNatsWsUrl());
  const [subject, setSubject] = useState(SUBJECT_PRESETS[0].subject);
  const [status, setStatus] = useState<
    "disconnected" | "connecting" | "connected" | "error"
  >("disconnected");
  const [statusError, setStatusError] = useState<Error | null>(null);
  const [paused, setPaused] = useState(false);
  const [filter, setFilter] = useState("");
  const [messages, setMessages] = useState<NatsMessage[]>([]);
  const subRef = useRef<Subscription | null>(null);
  const leaseRef = useRef<NatsConnectionLease | null>(null);
  const pausedRef = useRef(false);
  const mountedRef = useRef(true);
  const attemptRef = useRef(0);
  // Generation of the latest connection attempt. Completions from an attempt
  // superseded by Unsubscribe (or a newer Subscribe) are discarded instead of
  // resurrecting a canceled subscription.

  // Drop this page's lease on the shared websocket. The connection closes only
  // when no other owner (for example the Device Facts page) still holds one.
  const releaseLease = useCallback(async () => {
    const lease = leaseRef.current;
    leaseRef.current = null;
    await lease?.release();
  }, []);

  useEffect(() => {
    pausedRef.current = paused;
  }, [paused]);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      subRef.current?.unsubscribe();
      subRef.current = null;
      releaseLease();
    };
  }, [releaseLease]);

  const subscribe = async () => {
    setStatusError(null);
    if (subRef.current) {
      return;
    }
    attemptRef.current += 1;
    const attempt = attemptRef.current;
    const target = subject.trim() || SUBJECT_PRESETS[0].subject;
    setStatus("connecting");
    try {
      const lease = await acquireNatsConnection();
      if (attempt !== attemptRef.current) {
        // Superseded by Unsubscribe: don't resurrect the subscription.
        await lease.release();
        return;
      }
      if (!mountedRef.current) {
        await lease.release();
        return;
      }
      leaseRef.current = lease;
      const nc = lease.connection;
      const sub = nc.subscribe(target);
      subRef.current = sub;
      setStatus("connected");
      const iterator = sub[Symbol.asyncIterator]();
      const finish = () => {
        if (subRef.current === sub) {
          subRef.current = null;
          setStatus("disconnected");
          releaseLease();
        }
      };
      const pump = async (): Promise<void> => {
        try {
          const next = await iterator.next();
          if (next.done) {
            finish();
            return;
          }
          if (!pausedRef.current) {
            const message = next.value;
            const entry = decodeNatsMessage(message.subject, message.data);
            setMessages((prev) => [entry, ...prev].slice(0, MAX_MESSAGES));
          }
          pump();
        } catch (error) {
          setStatusError(
            error instanceof Error ? error : new Error(String(error))
          );
          setStatus("error");
          finish();
        }
      };
      pump();
    } catch (error) {
      setStatusError(error instanceof Error ? error : new Error(String(error)));
      setStatus("error");
    }
  };

  const unsubscribe = () => {
    // Invalidate any in-flight connection attempt so its completion is discarded.
    attemptRef.current += 1;
    subRef.current?.unsubscribe();
    subRef.current = null;
    setStatus("disconnected");
    releaseLease();
  };

  const handleSubscribe = () => {
    subscribe();
  };
  const visible = messages.filter((m) => !filter || m.subject.includes(filter));

  return (
    <div>
      <div className="flex flex-wrap items-center gap-2">
        <Input
          aria-label="NATS websocket URL"
          placeholder="ws://127.0.0.1:4223"
          className="text-label w-56 font-mono"
          value={wsUrl}
          onChange={(e) => {
            setWsUrl(e.target.value);
            persistNatsWsUrl(e.target.value.trim());
          }}
        />
        <Input
          aria-label="Subject (supports * and >)"
          placeholder="hearth.v1.adapter.>"
          className="text-label w-96 flex-1 font-mono"
          value={subject}
          onChange={(e) => setSubject(e.target.value)}
        />
        <StatusChip
          label="nats"
          status={status === "connected" ? "ok" : status}
        />
      </div>
      <div className="mt-2 flex flex-wrap gap-1.5">
        {SUBJECT_PRESETS.map((p) => (
          <Button
            key={p.label}
            size="default"
            variant={subject === p.subject ? "secondary" : "ghost"}
            onClick={() => setSubject(p.subject)}
          >
            {p.label}
          </Button>
        ))}
      </div>
      <div className="mt-3 flex flex-wrap items-center gap-2">
        <Button
          size="default"
          disabled={status !== "disconnected"}
          onClick={handleSubscribe}
        >
          Subscribe
        </Button>
        <Button
          size="default"
          variant="outline"
          disabled={status === "disconnected"}
          onClick={unsubscribe}
        >
          Unsubscribe
        </Button>
        <Button
          size="default"
          variant="outline"
          onClick={() => setPaused((p) => !p)}
        >
          {paused ? "Resume" : "Pause"}
        </Button>
        <Button size="default" variant="ghost" onClick={() => setMessages([])}>
          Clear
        </Button>
        <Input
          aria-label="Filter by subject"
          placeholder="Filter buffered subjects…"
          className="w-56"
          value={filter}
          onChange={(e) => setFilter(e.target.value)}
        />
        <span className="text-muted-foreground text-label">
          {messages.length} buffered (max {MAX_MESSAGES}), newest first
          {paused && " · paused"}
        </span>
      </div>
      {statusError && <ErrorBox error={statusError} />}
      <Table className="mt-3" aria-label="NATS messages">
        <TableHeader>
          <TableRow>
            <TableHead className="w-24">Received</TableHead>
            <TableHead className="w-[28rem]">Subject</TableHead>
            <TableHead>Payload</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {visible.length === 0 && (
            <EmptyRow
              colSpan={3}
              message={
                status === "connected"
                  ? "Subscribed — waiting for messages."
                  : "Not subscribed. Pick a subject and press Subscribe."
              }
            />
          )}
          {visible.map((m, i) => (
            <TableRow key={`${m.at}-${i}`} className="align-top">
              <TableCell className="text-muted-foreground text-label font-mono whitespace-nowrap">
                {m.at}
              </TableCell>
              <TableCell className="text-label font-mono break-all whitespace-normal">
                {m.subject}
              </TableCell>
              <TableCell className="whitespace-normal">
                {m.json === null ? (
                  <pre className="text-label m-0 break-all whitespace-pre-wrap">
                    {m.payload.slice(0, 2000)}
                  </pre>
                ) : (
                  <JsonCode
                    code={JSON.stringify(m.json, null, 1).slice(0, 2000)}
                  />
                )}
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  );
};

const serverStats = z.looseObject({
  version: z.string(),
  uptime: z.string(),
  connections: z.number(),
  total_connections: z.number(),
  in_msgs: z.number(),
  out_msgs: z.number(),
  in_bytes: z.number(),
  out_bytes: z.number(),
  mem: z.number(),
});

const connections = z.looseObject({
  connections: z
    .array(
      z.looseObject({
        cid: z.number(),
        kind: z.string().optional(),
        ip: z.string(),
        port: z.number(),
        subscriptions: z.number().optional(),
        subscriptions_list: z.array(z.string()).nullish(),
        in_msgs: z.number(),
        out_msgs: z.number(),
      })
    )
    .nullish(),
});

const stream = z.looseObject({
  name: z.string(),
  state: z.record(z.string(), z.unknown()).nullish(),
  consumer_detail: z.array(z.record(z.string(), z.unknown())).nullish(),
});
const jetStream = z.looseObject({
  account_details: z
    .array(
      z.looseObject({
        name: z.string().optional(),
        account: z.string().optional(),
        stream_detail: z.array(stream).nullish(),
      })
    )
    .nullish(),
});

const monitoringError = ({
  error,
  isFetching,
  isRefetchError,
}: {
  error: Error | null;
  isFetching: boolean;
  isRefetchError: boolean;
}) => {
  if (isFetching || !error) {
    return null;
  }
  return (
    <>
      <ErrorBox error={error} />
      {isRefetchError && (
        <output>Not refreshed. Showing the last result.</output>
      )}
    </>
  );
};

const ServerInfo = () => {
  const varz = useQuery({
    queryKey: ["nats-monitor", "/varz"],
    queryFn: ({ queryKey, signal }) =>
      monitorFetch(queryKey[1], signal, serverStats),
    refetchInterval: 10_000,
  });
  const conns = useQuery({
    queryKey: ["nats-monitor", "/connz?subs=1"],
    queryFn: ({ queryKey, signal }) =>
      monitorFetch(queryKey[1], signal, connections),
  });
  const jsz = useQuery({
    queryKey: ["nats-monitor", "/jsz?streams=true&consumers=true"],
    queryFn: ({ queryKey, signal }) =>
      monitorFetch(queryKey[1], signal, jetStream),
  });

  const observations = jsz.data?.account_details
    ?.flatMap((account) => account.stream_detail ?? [])
    .find((entry) => entry.name === "HEARTH_OBSERVATIONS_V1");
  const rows = conns.data?.connections ?? [];
  const handleRefreshJsz = () => {
    void jsz.refetch({ cancelRefetch: false });
  };
  const handleRefreshConns = () => {
    void conns.refetch({ cancelRefetch: false });
  };

  return (
    <div className="grid items-start gap-3 xl:grid-cols-2">
      <Card size="compact">
        <div className="flex items-center gap-2">
          <span className="text-label font-medium">Server</span>
          {varz.isFetching && (
            <span className="text-muted-foreground text-label">Loading…</span>
          )}
        </div>
        {monitoringError(varz)}
        {varz.data && (
          <Facts
            rows={[
              ["Version", varz.data.version],
              ["Uptime", varz.data.uptime],
              [
                "Connections",
                `${varz.data.connections} current / ${varz.data.total_connections} total`,
              ],
              [
                "Messages in/out",
                `${varz.data.in_msgs} / ${varz.data.out_msgs}`,
              ],
              [
                "Bytes in/out",
                `${varz.data.in_bytes} / ${varz.data.out_bytes}`,
              ],
              ["Memory", `${varz.data.mem} bytes`],
            ]}
          />
        )}
        <RawJson value={varz.data} title="Raw /varz JSON" />
      </Card>

      <Card size="compact">
        <div className="flex items-center justify-between gap-2">
          <span className="text-label font-medium">
            JetStream: HEARTH_OBSERVATIONS_V1
          </span>
          <Button size="default" variant="outline" onClick={handleRefreshJsz}>
            Refresh
          </Button>
        </div>
        {monitoringError(jsz)}
        {observations?.state && (
          <Facts
            rows={Object.entries(observations.state).map(
              ([k, v]) => [k, JSON.stringify(v)] as [string, string]
            )}
          />
        )}
        {(observations?.consumer_detail ?? []).map((c) => (
          <div key={String(c.name ?? "consumer")} className="mt-3">
            <span className="text-label font-medium">
              Consumer {String(c.name ?? "?")}
            </span>
            <Facts
              rows={Object.entries(c).map(
                ([k, v]) => [k, JSON.stringify(v)] as [string, string]
              )}
            />
          </div>
        ))}
        {jsz.data && !observations && (
          <p className="text-muted-foreground text-label mt-2">
            Stream not found (is hearthd running?).
          </p>
        )}
        <RawJson value={jsz.data} title="Raw /jsz JSON" />
      </Card>

      <Card size="compact" className="xl:col-span-2">
        <div className="flex items-center justify-between gap-2">
          <span className="text-label font-medium">Connections</span>
          <Button size="default" variant="outline" onClick={handleRefreshConns}>
            Refresh
          </Button>
        </div>
        {monitoringError(conns)}
        <Table className="mt-2" aria-label="NATS connections">
          <TableHeader>
            <TableRow>
              <TableHead className="w-16">CID</TableHead>
              <TableHead className="w-20">Kind</TableHead>
              <TableHead className="w-48">Remote</TableHead>
              <TableHead>Subscriptions</TableHead>
              <TableHead className="w-32">Msgs in/out</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {conns.data && rows.length === 0 && (
              <EmptyRow colSpan={5} message="No connections reported." />
            )}
            {rows.map((c) => (
              <TableRow key={c.cid} className="align-top">
                <TableCell className="text-label font-mono">{c.cid}</TableCell>
                <TableCell>{c.kind}</TableCell>
                <TableCell className="text-label font-mono">
                  {c.ip}:{c.port}
                </TableCell>
                <TableCell className="text-muted-foreground text-label font-mono break-all whitespace-normal">
                  {c.subscriptions ?? "—"}
                  {(c.subscriptions_list ?? []).length > 0 &&
                    `: ${(c.subscriptions_list ?? []).join(", ")}`}
                </TableCell>
                <TableCell className="text-label font-mono">
                  {c.in_msgs} / {c.out_msgs}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </Card>
    </div>
  );
};

export default function NatsPage() {
  return (
    <div>
      <PageHeader
        title="NATS"
        description="Live wire traffic and server introspection. Requires NATS WebSocket and monitoring listeners."
      />
      <Section title="Live messages (websocket)">
        <LiveMessages />
      </Section>
      <Section title="Server info (monitoring)">
        <ServerInfo />
      </Section>
    </div>
  );
}
