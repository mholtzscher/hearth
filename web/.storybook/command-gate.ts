import { http, HttpResponse } from "msw";
import type { SetupWorker } from "msw/browser";
import { expect, waitFor } from "storybook/test";

import type { CommandRequest } from "../src/api/commands";

/** Hold the first POST and count all sends until the UI settles. */
export const withPendingCommand = async (
  msw: Pick<SetupWorker, "use">,
  entityId: string,
  expected: CommandRequest,
  {
    pending,
    settled,
    outcome = "apply",
  }: {
    pending: () => Promise<void>;
    settled: () => Promise<void>;
    outcome?: "apply" | "reject";
  }
) => {
  const requests: Request[] = [];
  const path = `/v1/entities/${encodeURIComponent(entityId)}/commands`;
  const url = new URL(path, location.href);
  let active = true;
  const release = Promise.withResolvers<undefined>();
  const gate = http.post(
    ({ request }) => active && request.url === url.href,
    async ({ request }) => {
      requests.push(request.clone());
      if (requests.length > 1) {
        return;
      }
      await release.promise;
      return outcome === "reject"
        ? HttpResponse.json({ detail: "Rejected" }, { status: 502 })
        : undefined;
    }
  );
  msw.use(gate);
  try {
    await pending();
    await waitFor(() => expect(requests).toHaveLength(1));
    await expect(await requests[0].json()).toStrictEqual(expected);
    release.resolve(undefined);
    await settled();
    await expect(requests).toHaveLength(1);
  } finally {
    active = false;
    release.resolve(undefined);
  }
};
