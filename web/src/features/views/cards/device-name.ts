import { useEffect, useState } from "react";
import { z } from "zod";

import { apiFetch, getBaseUrl } from "../../../api/client";

const deviceNameBody = z.object({ id: z.string(), name: z.string() });

const names = new Map<string, Promise<string | undefined>>();

/** Drops every cached Device name; tests use it to start from a clean slate. */
export const resetDeviceNames = () => names.clear();

const readName = async (
  deviceId: string,
  key: string
): Promise<string | undefined> => {
  try {
    const body = await apiFetch(
      `/v1/devices/${encodeURIComponent(deviceId)}?entity_limit=1`,
      undefined,
      (text) => deviceNameBody.parse(JSON.parse(text))
    );
    return body.name.trim() || undefined;
  } catch {
    // A failed read is forgotten so the next open tries again.
    names.delete(key);
    return undefined;
  }
};

/** One light read per Device, shared by every Source that names it. */
const deviceName = (deviceId: string): Promise<string | undefined> => {
  const key = `${getBaseUrl()}|${deviceId}`;
  const cached = names.get(key);
  if (cached) {
    return cached;
  }
  const read = readName(deviceId, key);
  names.set(key, read);
  return read;
};

/** The Device's name once read; undefined while loading, empty, or failed. Reads only while enabled. */
export const useDeviceName = (
  deviceId: string | undefined,
  enabled: boolean
): string | undefined => {
  const [loaded, setLoaded] = useState<{ id: string; name?: string }>();
  useEffect(() => {
    if (!enabled || !deviceId) {
      return;
    }
    let current = true;
    const load = async () => {
      const name = await deviceName(deviceId);
      if (current) {
        setLoaded({ id: deviceId, name });
      }
    };
    void load();
    return () => {
      current = false;
    };
  }, [deviceId, enabled]);
  return loaded && loaded.id === deviceId ? loaded.name : undefined;
};
