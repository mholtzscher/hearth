import { useEffect, useState } from "react";
import { z } from "zod";

import { ReadFailure } from "./read-failure";
import type { ProblemDetail } from "./types.ts";

export { ReadFailure };
export type { ReadFailureKind } from "./read-failure";

const problemSchema = z.looseObject({
  type: z.string().optional(),
  title: z.string().optional(),
  status: z.number().optional(),
  detail: z.string().optional(),
  instance: z.string().optional(),
  code: z.string().optional(),
});

const parseErrorBody = (text: string): unknown => {
  try {
    return JSON.parse(text);
  } catch {
    return undefined;
  }
};

const problemDetail = (
  body: unknown,
  status: number
): ProblemDetail | string => {
  const result = problemSchema.safeParse(body);
  if (!result.success) {
    return `HTTP ${status}`;
  }
  return { ...result.data, status };
};

export const decodeProblem = (text: string, status: number) =>
  problemDetail(parseErrorBody(text), status);

const isCancellation = (cause: unknown) =>
  typeof cause === "object" &&
  cause !== null &&
  "name" in cause &&
  cause.name === "AbortError";

export class ApiError extends Error {
  status: number;
  detail: ProblemDetail | string;
  constructor(status: number, detail: ProblemDetail | string) {
    super(
      typeof detail === "string"
        ? detail
        : detail.detail || detail.title || `HTTP ${status}`
    );
    this.name = "ApiError";
    this.status = status;
    this.detail = detail;
  }
}

/** Base URL for hearthd. Empty string = same origin (vite dev proxy). */
export const getBaseUrl = (): string =>
  localStorage.getItem("hearth.baseUrl") ?? "";

export const setBaseUrl = (value: string): void => {
  const next = value.replace(/\/$/u, "");
  const prev = localStorage.getItem("hearth.baseUrl") ?? "";
  if (prev === next) {
    return;
  }
  localStorage.setItem("hearth.baseUrl", next);
  baseUrlVersion += 1;
  for (const listener of baseUrlListeners) {
    listener();
  }
};

let baseUrlVersion = 0;
const baseUrlListeners = new Set<() => void>();

/** Reactive base-URL generation for request identity. */
export const useBaseUrlVersion = (): number => {
  const [version, setVersion] = useState(baseUrlVersion);
  useEffect(() => {
    const listener = () => setVersion(baseUrlVersion);
    baseUrlListeners.add(listener);
    return () => {
      baseUrlListeners.delete(listener);
    };
  }, []);
  return version;
};

const joinUrl = (base: string, path: string): string => {
  if (!base) {
    return path;
  }
  return `${base}${path}`;
};

const decodeRead = <T>(text: string, decode: (text: string) => T): T => {
  try {
    return decode(text);
  } catch (error) {
    if (!(error instanceof SyntaxError)) {
      throw error;
    }
    throw new ReadFailure(
      "invalid-response",
      "Hearth returned an invalid response.",
      error
    );
  }
};

const handleNonOk = <T>(
  status: number,
  text: string,
  decode?: (status: number, body: unknown) => T | undefined
): T => {
  const body = parseErrorBody(text);
  const result = decode?.(status, body);
  if (result !== undefined) {
    return result;
  }
  throw new ApiError(status, problemDetail(body, status));
};

export const apiFetch = async <T>(
  path: string,
  init?: RequestInit,
  decode: (text: string) => T = JSON.parse,
  decodeNonOk?: (status: number, body: unknown) => T | undefined
): Promise<T> => {
  // Only send a JSON content type with a body: it makes even GETs preflighted
  // cross-origin, while hearthd serves no CORS headers.
  const body = init?.body;
  const hasBody = body !== undefined && body !== null;
  const method = init?.method?.toUpperCase() ?? "GET";
  const read = method === "GET" || method === "HEAD";
  const url = joinUrl(getBaseUrl(), path);
  let res: Response;
  let text: string;
  try {
    res = await fetch(url, {
      ...init,
      headers: {
        ...(hasBody ? { "content-type": "application/json" } : {}),
        ...init?.headers,
      },
    });
    text = await res.text();
  } catch (error) {
    if (!read || init?.signal?.aborted || isCancellation(error)) {
      throw error;
    }
    throw new ReadFailure("network", "Could not reach Hearth.", error);
  }
  if (!res.ok) {
    return handleNonOk(res.status, text, decodeNonOk);
  }
  if (!read || method === "HEAD") {
    return text ? decode(text) : (undefined as T);
  }
  return decodeRead(text, decode);
};
