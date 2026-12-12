import { useEffect, useRef, useState } from "react";

import { readDeviceFactSnapshot } from "../../api/device-facts.ts";
import type { DeviceFact, DeviceFactSnapshot } from "../../api/device-facts.ts";
import { acquireNatsConnection } from "../../api/nats.ts";
import type { NatsConnectionLease } from "../../api/nats.ts";

export type SnapshotState = "idle" | "reading" | "ready" | "error";

const EMPTY_FACTS: DeviceFact[] = [];

type SnapshotReadOutcome =
  | { lease: NatsConnectionLease | null; result: DeviceFactSnapshot }
  | { lease: NatsConnectionLease | null; error: unknown };

/** One snapshot attempt: acquire the ephemeral consumer, read, and hand back the
    lease so the caller owns releasing it after publishing (or discarding) the
    result. The lease is returned even on failure so nothing is left behind. */
const performSnapshotRead = async (): Promise<SnapshotReadOutcome> => {
  let lease: NatsConnectionLease | null = null;
  try {
    lease = await acquireNatsConnection();
    const result = await readDeviceFactSnapshot(lease.connection);
    return { lease, result };
  } catch (error) {
    return { lease, error };
  }
};

export const useFactSnapshot = () => {
  const [snapshotState, setSnapshotState] = useState<SnapshotState>("reading");
  const [snapshotMeta, setSnapshotMeta] = useState<DeviceFactSnapshot | null>(
    null
  );
  const [snapshotError, setSnapshotError] = useState<Error | null>(null);
  const [snapshotRequest, setSnapshotRequest] = useState(1);
  const snapshotAttemptRef = useRef<{ request: number } | null>(null);

  const refreshSnapshot = () => {
    // Invalidate any in-flight read before starting the replacement attempt.
    snapshotAttemptRef.current = null;
    setSnapshotState("reading");
    setSnapshotError(null);
    setSnapshotRequest((request) => request + 1);
  };

  useEffect(() => {
    // Every effect setup owns a distinct attempt, including StrictMode replay.
    const attempt = { request: snapshotRequest };
    snapshotAttemptRef.current = attempt;
    void (async () => {
      const outcome = await performSnapshotRead();
      if (attempt !== snapshotAttemptRef.current) {
        await outcome.lease?.release();
        return;
      }
      if ("error" in outcome) {
        setSnapshotError(
          outcome.error instanceof Error
            ? outcome.error
            : new Error(String(outcome.error))
        );
        setSnapshotState("error");
      } else {
        setSnapshotMeta(outcome.result);
        setSnapshotState("ready");
      }
      await outcome.lease?.release();
    })();
    return () => {
      snapshotAttemptRef.current = null;
    };
  }, [snapshotRequest]);

  return {
    snapshotFacts: snapshotMeta?.facts ?? EMPTY_FACTS,
    snapshotState,
    snapshotMeta,
    snapshotError,
    refreshSnapshot,
  };
};
