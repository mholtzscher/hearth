import { useEffect, useRef, useState } from "react";

import {
  dedupeDeviceFacts,
  startDeviceFactLive,
} from "../../api/device-facts.ts";
import type { DeviceFact, DeviceFactLive } from "../../api/device-facts.ts";
import { acquireNatsConnection } from "../../api/nats.ts";
import type { NatsConnectionLease } from "../../api/nats.ts";

/** Newest live deliveries kept in the page buffer; the retained snapshot has its own cap. */
const LIVE_BUFFER_LIMIT = 200;
export type LiveState = "off" | "connecting" | "live" | "error";

export const useLiveFacts = () => {
  const [liveFacts, setLiveFacts] = useState<DeviceFact[]>([]);
  const [liveState, setLiveState] = useState<LiveState>("off");
  const [liveError, setLiveError] = useState<Error | null>(null);
  const [liveConsumer, setLiveConsumer] = useState<string | null>(null);
  const [liveDelivered, setLiveDelivered] = useState(0);
  const [liveMalformed, setLiveMalformed] = useState(0);
  const [frozenAt, setFrozenAt] = useState<string | null>(null);

  const mountedRef = useRef(true);
  const liveGenerationRef = useRef(0);
  const liveRef = useRef<{
    live: DeviceFactLive;
    lease: NatsConnectionLease;
  } | null>(null);

  const enableLive = async () => {
    liveGenerationRef.current += 1;
    const generation = liveGenerationRef.current;
    setLiveState("connecting");
    setLiveError(null);
    setLiveDelivered(0);
    setLiveMalformed(0);
    let lease: NatsConnectionLease | null = null;
    try {
      lease = await acquireNatsConnection();
      if (generation !== liveGenerationRef.current || !mountedRef.current) {
        await lease.release();
        return;
      }
      const live = await startDeviceFactLive(lease.connection, {
        onFact: (fact) => {
          if (generation !== liveGenerationRef.current) {
            return;
          }
          setLiveFacts((prev) =>
            dedupeDeviceFacts([fact, ...prev]).slice(0, LIVE_BUFFER_LIMIT)
          );
          setLiveDelivered((count) => count + 1);
        },
        onMalformed: () => {
          if (generation !== liveGenerationRef.current) {
            return;
          }
          setLiveMalformed((count) => count + 1);
        },
        onError: (err) => {
          if (generation !== liveGenerationRef.current) {
            return;
          }
          // The transport already deleted its consumer; drop the lease too.
          setLiveError(err);
          setLiveState("error");
          liveRef.current = null;
          void lease?.release();
        },
      });
      if (generation !== liveGenerationRef.current || !mountedRef.current) {
        await live.close();
        await lease.release();
        return;
      }
      liveRef.current = { live, lease };
      setLiveConsumer(live.consumer);
      setLiveState("live");
    } catch (error) {
      await lease?.release();
      if (generation !== liveGenerationRef.current || !mountedRef.current) {
        return;
      }
      setLiveError(error instanceof Error ? error : new Error(String(error)));
      setLiveState("error");
    }
  };

  const disableLive = async () => {
    liveGenerationRef.current += 1;
    setLiveState("off");
    setLiveError(null);
    setFrozenAt(new Date().toISOString());
    const { current } = liveRef;
    liveRef.current = null;
    if (current) {
      await current.live.close();
      await current.lease.release();
    }
  };

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      // Invalidate pending attempts before closing the consumer and releasing its lease.
      liveGenerationRef.current += 1;
      const { current } = liveRef;
      liveRef.current = null;
      if (current) {
        void current.live.close().then(() => current.lease.release());
      }
    };
  }, []);

  const setLiveEnabled = (next: boolean) => {
    if (next) {
      void enableLive();
    } else {
      void disableLive();
    }
  };
  const clearLiveFacts = () => {
    setLiveFacts([]);
  };

  return {
    liveFacts,
    liveState,
    liveError,
    liveConsumer,
    liveDelivered,
    liveMalformed,
    frozenAt,
    setLiveEnabled,
    clearLiveFacts,
  };
};
