import { afterEach, describe, expect, it, vi } from "vitest";

import outcomes from "../../../contracts/commands/v1/outcomes.json";
import { CommandError, executeCommand } from "./commands";
import type { CommandFailure } from "./commands";

const commandId = "cmd_01890f47-7a6b-7c4d-8e9f-0123456789ab";

const responseFor = ({ status, body }: { status: number; body: unknown }) =>
  Response.json(body, {
    status,
    headers: {
      "content-type":
        status === 200 ? "application/json" : "application/problem+json",
    },
  });

const failureOf = async (response: () => Response): Promise<CommandFailure> => {
  vi.stubGlobal("fetch", response);
  let error: unknown;
  try {
    await executeCommand("ent_one", {
      operation: "set",
      parameters: { value: true },
    });
  } catch (error_) {
    error = error_;
  }
  if (error === undefined) {
    throw new Error("expected a failure");
  }
  expect(error).toBeInstanceOf(CommandError);
  if (!(error instanceof CommandError)) {
    throw new TypeError("expected a CommandError", { cause: error });
  }
  return error.failure;
};

describe(executeCommand, () => {
  afterEach(() => vi.unstubAllGlobals());

  it("posts the operation and parameters and returns the satisfied evidence", async () => {
    const fetcher = vi.fn<typeof fetch>(() =>
      Promise.resolve(responseFor(outcomes.satisfied))
    );
    vi.stubGlobal("fetch", fetcher);
    await expect(
      executeCommand("ent_one", {
        operation: "set",
        parameters: { value: true },
      })
    ).resolves.toStrictEqual({
      command_id: commandId,
      status: "satisfied",
      observation_id: "obs_01890f47-7a6b-7c4d-8e9f-0123456789ab",
      value: true,
    });
    expect(fetcher).toHaveBeenCalledWith(
      "/v1/entities/ent_one/commands",
      expect.objectContaining({
        method: "POST",
        body: '{"operation":"set","parameters":{"value":true}}',
      })
    );
  });

  it("returns a dispatched receipt without observation evidence", async () => {
    vi.stubGlobal("fetch", () => responseFor(outcomes.dispatched));
    await expect(
      executeCommand("ent_one", {
        operation: "trigger",
        parameters: { name: "blink" },
      })
    ).resolves.toStrictEqual({ command_id: commandId, status: "dispatched" });
  });

  it.each([
    ["disabled", { kind: "disabled", commandId }],
    ["admissionClosed", { kind: "unreachable" }],
    ["adapterUnhealthy", { kind: "unreachable" }],
    ["unavailable", { kind: "unreachable" }],
    ["rejected", { kind: "rejected" }],
    ["timeout", { kind: "unconfirmed" }],
    ["invalid", { kind: "invalid" }],
    ["notFound", { kind: "not-found" }],
    ["internal", { kind: "internal" }],
  ] satisfies [keyof typeof outcomes, CommandFailure][])(
    "maps the %s problem to its failure",
    async (name, expected) => {
      await expect(
        failureOf(() => responseFor(outcomes[name]))
      ).resolves.toStrictEqual(expected);
    }
  );

  it("treats an unexpected status as an internal failure", async () => {
    await expect(
      failureOf(() => Response.json({ status: 413 }, { status: 413 }))
    ).resolves.toStrictEqual({ kind: "internal" });
  });

  it("reports a request that never completed as a network failure", async () => {
    await expect(
      failureOf(() => {
        throw new TypeError("Failed to fetch");
      })
    ).resolves.toStrictEqual({ kind: "network" });
  });

  it("rejects an empty success body as an internal failure", async () => {
    await expect(
      failureOf(() => new Response(null, { status: 200 }))
    ).resolves.toStrictEqual({ kind: "internal" });
  });

  it("rejects a malformed success body as an internal failure", async () => {
    await expect(
      failureOf(() =>
        Response.json({ command_id: "cmd_1", status: "satisfied" })
      )
    ).resolves.toStrictEqual({ kind: "internal" });
  });
});
