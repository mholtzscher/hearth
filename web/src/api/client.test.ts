import { afterEach, describe, expect, it, vi } from "vitest";
import { z } from "zod";

import { ApiError, apiFetch, ReadFailure } from "./client";
import { problemCode } from "./problem";

const respond = (body: string | null, status = 200) => {
  vi.stubGlobal(
    "fetch",
    vi.fn<typeof fetch>().mockResolvedValue(new Response(body, { status }))
  );
};

describe(apiFetch, () => {
  afterEach(() => vi.unstubAllGlobals());

  it("preserves conflict diagnostics and trusts the HTTP status", async () => {
    const problem = {
      title: "Conflict",
      detail: "The revision changed.",
      code: "revision_conflict",
      status: 400,
      diagnostics: [{ path: "steps.0" }],
    };
    respond(JSON.stringify(problem), 409);
    const decode = vi.fn<(text: string) => unknown>();
    const error: unknown = await apiFetch(
      "/v1/automations/example",
      { method: "PUT" },
      decode
    ).catch((error_: unknown) => error_);
    expect(error).toBeInstanceOf(ApiError);
    expect(error).toMatchObject({
      status: 409,
      detail: { ...problem, status: 409 },
      message: problem.detail,
    });
    expect(problemCode(error)).toBe(problem.code);
    expect(decode).not.toHaveBeenCalled();
  });

  it.each([
    "<html>private proxy error</html>",
    "private proxy error",
    "{",
    "null",
    "[]",
    '{"title":42,"detail":"private"}',
    '{"detail":{},"title":"private"}',
    '{"status":"502","detail":"private"}',
    '{"code":false,"detail":"private"}',
  ])("hides invalid HTTP error content: %s", async (body) => {
    respond(body, 502);
    await expect(apiFetch("/readyz")).rejects.toMatchObject({
      status: 502,
      message: "HTTP 502",
      detail: "HTTP 502",
    });
  });

  it("keeps empty readiness failures distinct from network failures", async () => {
    respond(null, 503);
    const request = apiFetch("/readyz");
    await expect(request).rejects.toBeInstanceOf(ApiError);
    await expect(request).rejects.toMatchObject({ status: 503 });

    const cause = new TypeError("private network details");
    vi.stubGlobal("fetch", vi.fn<typeof fetch>().mockRejectedValue(cause));
    await expect(apiFetch("/readyz")).rejects.toMatchObject({
      kind: "network",
      message: "Could not reach Hearth.",
      cause,
    });
  });

  it.each(["<html>private</html>", ""])(
    "reports invalid required JSON without exposing parser text: %s",
    async (body) => {
      respond(body);
      const request = apiFetch("/readyz");
      await expect(request).rejects.toBeInstanceOf(ReadFailure);
      await expect(request).rejects.toMatchObject({
        kind: "invalid-response",
        message: "Hearth returned an invalid response.",
        cause: expect.any(SyntaxError),
      });
    }
  );

  it("preserves domain errors from custom read decoders", async () => {
    respond('{"id":"other"}');
    const mismatch = new Error("The resource returned incompatible data.");
    await expect(
      apiFetch("/v1/entities/example", {}, () => {
        throw mismatch;
      })
    ).rejects.toBe(mismatch);
  });

  it("preserves schema errors used by view bindings", async () => {
    respond("{}");
    await expect(
      apiFetch("/v1/entities/example", {}, (text) =>
        z.object({ id: z.string() }).parse(JSON.parse(text))
      )
    ).rejects.toBeInstanceOf(z.ZodError);
  });

  it("propagates cancellation while reading the body", async () => {
    const cause = new DOMException("Cancelled", "AbortError");
    const response = new Response();
    vi.spyOn(response, "text").mockRejectedValue(cause);
    vi.stubGlobal("fetch", vi.fn<typeof fetch>().mockResolvedValue(response));
    await expect(apiFetch("/readyz")).rejects.toBe(cause);
  });

  it("allows a bodyless delete", async () => {
    respond(null, 204);
    await expect(
      apiFetch("/v1/dashboards/example", { method: "DELETE" })
    ).resolves.toBeUndefined();
  });

  it("leaves a lost write to its caller without repeating it", async () => {
    const cause = new TypeError("Disconnected");
    const fetcher = vi.fn<typeof fetch>().mockRejectedValue(cause);
    vi.stubGlobal("fetch", fetcher);
    await expect(
      apiFetch("/v1/entities/example/commands", { method: "POST" })
    ).rejects.toBe(cause);
    expect(fetcher).toHaveBeenCalledOnce();
  });
});
