import { getBaseUrl } from "./client.ts";

export const coreRead = <T>(read: (signal: AbortSignal) => Promise<T>) => {
  const baseUrl = getBaseUrl();
  return async ({ signal }: { signal: AbortSignal }): Promise<T> => {
    // Let Strict Mode discard its first subscription before dispatch.
    await Promise.resolve();
    signal.throwIfAborted();
    // Retained options must never dispatch against a different Core.
    if (getBaseUrl() !== baseUrl) {
      throw new DOMException("Core changed", "AbortError");
    }
    return read(signal);
  };
};
