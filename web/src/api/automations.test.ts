import { afterEach, describe, expect, it, vi } from "vitest";

import { readAutomationDocument } from "../features/automations/document";
import {
  createAutomation,
  deleteAutomation,
  replaceAutomation,
} from "./automations";

describe("automation requests", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("puts the revision in the PUT envelope and the DELETE query only", async () => {
    const document = readAutomationDocument(
      '{"name":"Exact","enabled":false,"variables":{"n":9007199254740993},"triggers":[],"steps":[{"id":"d","kind":"delay","duration_ms":1}]}'
    );
    const requests: { path: string; init: RequestInit }[] = [];
    vi.stubGlobal("fetch", (path: string, init: RequestInit) => {
      requests.push({ path, init });
      if (init.method === "DELETE") {
        return new Response(null, { status: 204 });
      }
      return new Response(
        `{"id":"aut_example","revision":4,"definition":${document.source}}`
      );
    });
    await createAutomation(document);
    await replaceAutomation("aut_example", 3, document);
    await deleteAutomation("aut_example", 4);
    expect(
      requests.map((item) => [item.init.method, item.path, item.init.body])
    ).toStrictEqual([
      ["POST", "/v1/automations", document.source],
      [
        "PUT",
        "/v1/automations/aut_example",
        `{"expected_revision":3,"definition":${document.source}}`,
      ],
      ["DELETE", "/v1/automations/aut_example?expected_revision=4", undefined],
    ]);
  });
});
