import { getBaseUrl } from "./client.ts";

interface ReadContext {
  signal: AbortSignal;
}

export const coreRead = <T, Context extends ReadContext = ReadContext>(
  read: (signal: AbortSignal, context: Context) => Promise<T>
) => {
  const baseUrl = getBaseUrl();
  return async (context: Context): Promise<T> => {
    const { signal } = context;
    // Let Strict Mode discard its first subscription before dispatch.
    await Promise.resolve();
    signal.throwIfAborted();
    // Retained options must never dispatch against a different Core.
    if (getBaseUrl() !== baseUrl) {
      throw new DOMException("Core changed", "AbortError");
    }
    return read(signal, context);
  };
};
