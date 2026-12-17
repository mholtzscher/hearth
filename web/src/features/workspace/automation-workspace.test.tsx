// Router blockers and deferred fetch updates settle across a full event-loop turn.
import { setTimeout as delay } from "node:timers/promises";

import { useQuery } from "@tanstack/react-query";
import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { useRef } from "react";
import type { ReactNode } from "react";
import { createMemoryRouter, RouterProvider } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import type { AutomationArtifact, AutomationChanges } from "../../api/agent";
import { parseAutomationResponse } from "../../api/automation-json";
import { setBaseUrl, useBaseUrlVersion } from "../../api/client";
import { HearthQueryProvider } from "../../api/query-provider";
import type { Automation } from "../../api/types";
import {
  automationDetailOptions,
  automationListKey,
} from "../automations/automation-queries";
import { editAutomationDocument } from "../automations/document";
import {
  setAutomationName,
  stubFlowLayout,
} from "../automations/flow/flow-test-dom";
import { AutomationArtifactPreview } from "../conversation/automation-artifact-preview";
import { Canvas } from "../dashboards/canvas";
import { WorkspaceProvider, useWorkspace } from "./workspace";

const id = "aut_019a5b00-0000-7000-8000-000000000001";
const raw =
  '{"name":"Exact","enabled":false,"triggers":[],"variables":{"n":9007199254740993},"steps":[{"id":"wait","kind":"delay","duration_ms":1000}]}';
const saved = () =>
  parseAutomationResponse<Automation>(
    `{"id":"${id}","revision":3,"definition":${raw},"created_at":"now","updated_at":"now"}`
  );
const committed = () => {
  const base = saved();
  return {
    ...base,
    revision: 4,
    definition: { ...base.definition, name: "Proposed" },
  };
};
const proposal = {
  kind: "hearth.automation",
  artifact_id: "aart_019a5b00-0000-7000-8000-000000000002",
  schema_version: 1,
  mode: "replace",
  automation_id: id,
  expected_revision: 3,
  definition_json: raw.replace('"Exact"', '"Proposed"'),
} satisfies AutomationArtifact;
const suggestion = {
  kind: "hearth.automation_changes",
  artifact_id: proposal.artifact_id,
  schema_version: 1,
  base: {
    mode: "replace",
    automation_id: id,
    expected_revision: 3,
    definition_sha256: "a".repeat(64),
  },
  summary: "Rename and wait longer",
  changes: [
    { op: "set", target: "step:wait", pointer: "/duration_ms", value: 10_000 },
    { op: "set", target: "automation", pointer: "/name", value: "Proposed" },
  ],
  definition_json: proposal.definition_json.replace("1000", "10000"),
} satisfies AutomationChanges;
const inserted = { id: "extra", kind: "delay", duration_ms: 2000 };
const insert = {
  ...suggestion,
  artifact_id: id.replace("aut_", "aart_"),
  summary: "Add a wait",
  changes: [{ op: "insert", at: { after: "step:wait" }, value: inserted }],
  definition_json: raw.replace("]}", `,${JSON.stringify(inserted)}]}`),
} satisfies AutomationChanges;
const update = {
  ...suggestion,
  summary: "Extend the new wait",
  changes: [
    { op: "set", target: "step:extra", pointer: "/duration_ms", value: 3000 },
  ],
  definition_json: insert.definition_json.replace("2000", "3000"),
} satisfies AutomationChanges;

const json = (value: unknown, status = 200) => Response.json(value, { status });

const Harness = ({
  canvas = false,
  suggestions,
}: {
  canvas?: boolean;
  suggestions: AutomationChanges[];
}) => {
  const workspace = useWorkspace();
  const version = useRef<number | null>(null);
  return (
    <>
      <button type="button" onClick={() => workspace.selectAutomation(saved())}>
        Open saved
      </button>
      <button
        type="button"
        onClick={() =>
          workspace.selectArtifact({
            artifact: {
              kind: "hearth.automation",
              schema_version: 1,
              artifact_id: "aart_019a5b00-0000-7000-8000-000000000003",
              mode: "reference",
              automation_id: id,
            },
            base: null,
          })
        }
      >
        Open reference
      </button>
      <button type="button" onClick={() => workspace.newAutomation()}>
        New draft
      </button>
      <button
        type="button"
        onClick={() => {
          version.current = workspace.draftVersion;
        }}
      >
        Start turn
      </button>
      <button
        type="button"
        onClick={() =>
          workspace.receiveArtifact(
            { artifact: proposal, base: null },
            version.current ?? workspace.draftVersion
          )
        }
      >
        Receive proposal
      </button>
      <button
        type="button"
        onClick={() =>
          workspace.receiveArtifact(
            {
              artifact: { ...proposal, automation_id: id.replace(/1$/u, "9") },
              base: null,
            },
            version.current ?? workspace.draftVersion
          )
        }
      >
        Receive different target
      </button>
      <button
        type="button"
        onClick={() => {
          if (workspace.automationDraft) {
            workspace.editAutomation(
              editAutomationDocument(
                workspace.automationDraft.document,
                ["name"],
                '"Manual"'
              )
            );
          }
        }}
      >
        Edit name
      </button>
      <button type="button" onClick={() => workspace.setEditorValid(false)}>
        Invalidate
      </button>
      <button
        type="button"
        onClick={() => {
          void workspace.save();
        }}
      >
        Persist
      </button>
      <button
        type="button"
        onClick={() => {
          void workspace.save(true);
        }}
      >
        Copy
      </button>
      <button
        type="button"
        onClick={() => {
          void workspace.reload();
        }}
      >
        Reload
      </button>
      <button
        type="button"
        onClick={() => {
          for (const artifact of suggestions) {
            workspace.receiveArtifact(
              { artifact, base: null },
              version.current ?? workspace.draftVersion
            );
          }
        }}
      >
        Receive changes
      </button>
      <button
        type="button"
        onClick={() =>
          workspace.selectArtifact({
            artifact: {
              ...suggestion,
              base: { ...suggestion.base, expected_revision: 2 },
            },
            base: null,
          })
        }
      >
        Open stale suggestion
      </button>
      {suggestions.map((artifact) => (
        <AutomationArtifactPreview
          key={artifact.artifact_id}
          artifact={artifact}
          status={workspace.decisions[artifact.artifact_id]}
          active
          open={false}
          onSelect={() => workspace.selectArtifact({ artifact, base: null })}
        />
      ))}
      <output aria-label="Draft status">
        {workspace.automationDraft?.document.definition.name} ·{" "}
        {workspace.automationDraft?.base?.revision} ·{" "}
        {workspace.automationDraft?.dirty ? "dirty" : "clean"}
      </output>
      <pre data-testid="context">
        {JSON.stringify(workspace.automationContext)}
      </pre>
      {workspace.error && <p role="alert">{workspace.error}</p>}
      {canvas && workspace.automationDraft && <Canvas />}
    </>
  );
};
const ProposalControls = () => {
  const workspace = useWorkspace();
  return (
    <>
      <button
        type="button"
        onClick={() =>
          workspace.selectArtifact({ artifact: proposal, base: null })
        }
      >
        Open proposal
      </button>
      <button type="button" onClick={() => workspace.closeDraft()}>
        Close draft
      </button>
    </>
  );
};
const Library = ({ refresh }: { refresh: () => Promise<Automation[]> }) => {
  const version = useBaseUrlVersion();
  const detail = useQuery({
    ...automationDetailOptions(version, id),
    enabled: false,
    initialData: saved,
  });
  const list = useQuery({
    queryKey: [...automationListKey(version), "all"],
    queryFn: refresh,
    initialData: [saved()],
    staleTime: Infinity,
  });
  return (
    <p>
      Revision {detail.data.revision} · {list.status}
    </p>
  );
};
const mount = (
  canvas = false,
  library?: ReactNode,
  suggestions: AutomationChanges[] = [suggestion]
) => {
  const router = createMemoryRouter([
    {
      path: "*",
      element: (
        <WorkspaceProvider>
          {library}
          <ProposalControls />
          <Harness canvas={canvas} suggestions={suggestions} />
        </WorkspaceProvider>
      ),
    },
  ]);
  render(<RouterProvider router={router} />, {
    wrapper: HearthQueryProvider,
  });
  return router;
};
const openProposal = async () => {
  const previous = globalThis.fetch;
  vi.stubGlobal("fetch", (url: RequestInfo | URL, init?: RequestInit) =>
    String(url) === `/v1/automations/${id}`
      ? Promise.resolve(
          new Response(
            `{"id":"${id}","revision":3,"definition":${raw},"created_at":"now","updated_at":"now"}`
          )
        )
      : previous(url, init)
  );
  fireEvent.click(screen.getByText("Open proposal"));
  await screen.findByText("Proposed · 3 · dirty");
  vi.stubGlobal("fetch", previous);
};
const openProposalWithEdit = async () => {
  await openProposal();
  await setAutomationName("Temporary");
  await setAutomationName("Proposed");
};
const establishSavedControl = (action: string) => {
  if (action === "save") {
    return screen.getByRole("button", { name: "Save changes" });
  }
  if (action === "reload") {
    return screen.getByText("Reload");
  }
  return screen.getByRole("button", { name: "Discard changes" });
};

const context = () =>
  JSON.parse(screen.getByTestId("context").textContent ?? "{}");
describe("automation workspace", () => {
  beforeEach(stubFlowLayout);
  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
    localStorage.clear();
  });

  it("opens the complete create suggestion without the source draft", () => {
    mount(false, undefined, [
      {
        ...update,
        base: { mode: "create", definition_sha256: "a".repeat(64) },
      },
    ]);
    fireEvent.click(screen.getByRole("button", { name: "Open in canvas" }));
    expect(context()).toMatchObject({
      mode: "create",
      definition_json: update.definition_json,
    });
  });

  it("does not stream a rename into a different create draft", () => {
    mount(false, undefined, [
      {
        ...suggestion,
        base: { mode: "create", definition_sha256: "a".repeat(64) },
        changes: [
          {
            op: "set",
            target: "automation",
            pointer: "/name",
            value: "Proposed",
          },
        ],
      },
    ]);
    fireEvent.click(screen.getByText("New draft"));
    fireEvent.click(screen.getByText("Start turn"));
    fireEvent.click(screen.getByText("New draft"));
    fireEvent.click(screen.getByRole("button", { name: "Discard" }));
    const next = context();
    fireEvent.click(screen.getByText("Receive changes"));
    expect(context()).toStrictEqual(next);
    screen.getByText("Not applied");
  });

  it("reviews a whole proposal against the saved definition", async () => {
    mount();
    await openProposal();
    fireEvent.click(screen.getByText("Persist"));
    expect(screen.getByText("Save 1 change to Exact?")).toBeTruthy();
  });

  it("requires fresh review after a suggestion changes the draft during confirmation", () => {
    const fetcher = vi.fn<() => Promise<Response>>(() =>
      Promise.resolve(json(committed()))
    );
    vi.stubGlobal("fetch", fetcher);
    mount();
    fireEvent.click(screen.getByText("Open saved"));
    fireEvent.click(screen.getByText("Edit name"));
    fireEvent.click(screen.getByText("Persist"));
    fireEvent.click(screen.getByText("Receive changes"));
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(fetcher).not.toHaveBeenCalled();
    expect(screen.getByText("Save 2 changes to Exact?")).toBeTruthy();
  });

  it("applies successive suggestions in order with a separate undo for each", async () => {
    vi.stubGlobal("fetch", () => Promise.resolve(json({ items: [] })));
    mount(true, undefined, [insert, update]);
    fireEvent.click(screen.getByText("Open saved"));
    fireEvent.click(screen.getByText("Start turn"));
    fireEvent.click(screen.getByText("Receive changes"));
    expect(screen.getAllByText("Applied to the draft")).toHaveLength(2);
    expect(JSON.parse(context().definition_json).steps[1].duration_ms).toBe(
      3000
    );
    await act(async () => {
      await vi.dynamicImportSettled();
    });
    fireEvent.click(screen.getByRole("button", { name: "Edit" }));
    fireEvent.click(await screen.findByRole("button", { name: "Undo" }));
    expect(context().definition_json).toBe(insert.definition_json);
    fireEvent.click(screen.getByRole("button", { name: "Undo" }));
    expect(context().definition_json).toBe(raw);
  });

  it("keeps the entire draft if a later operation fails", () => {
    mount(false, undefined, [
      { ...suggestion, changes: [...suggestion.changes, ...update.changes] },
    ]);
    fireEvent.click(screen.getByText("Open saved"));
    fireEvent.click(screen.getByText("Receive changes"));
    expect(context().definition_json).toBe(raw);
    screen.getByText(/Couldn’t apply: The item or its destination/u);
  });

  it("explains a blocked suggestion when an editor field is unfinished", () => {
    mount();
    fireEvent.click(screen.getByText("Open saved"));
    fireEvent.click(screen.getByText("Start turn"));
    fireEvent.click(screen.getByText("Invalidate"));
    fireEvent.click(screen.getByText("Receive changes"));
    expect(
      screen.getByText(/Couldn’t apply: Fix the unfinished field/u)
    ).toBeTruthy();
  });

  it("applies a card from an older revision to the current draft and keeps its save revision", () => {
    mount();
    fireEvent.click(screen.getByText("Open saved"));
    fireEvent.click(screen.getByText("Open stale suggestion"));
    expect(context()).toMatchObject({
      expected_revision: 3,
      definition_json: suggestion.definition_json,
    });
  });

  it("keeps a replacement proposal unsaved after editing and reverting its proposed value", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn<(url: unknown, init?: RequestInit) => Promise<Response>>(() =>
        Promise.resolve(json({ items: [] }))
      )
    );
    mount(true);
    await openProposalWithEdit();
    expect(screen.getByText("· Unsaved changes").textContent).toBe(
      "· Unsaved changes"
    );
    expect(screen.getByRole("button", { name: "Save changes" })).toHaveProperty(
      "disabled",
      false
    );
  });

  it("blocks closing and navigating away from an edited replacement proposal", async () => {
    const fetcher = vi.fn<
      (url: unknown, init?: RequestInit) => Promise<Response>
    >(() => Promise.resolve(json({ items: [] })));
    vi.stubGlobal("fetch", fetcher);
    const router = mount(true);
    await openProposalWithEdit();
    fireEvent.click(screen.getByText("Close draft"));
    expect(
      screen.getByRole("alertdialog", { name: "Keep your changes?" })
        .textContent
    ).toContain("This draft has unsaved changes.");
    fireEvent.click(screen.getByRole("button", { name: "Stay" }));
    await act(async () => {
      void router.navigate("/elsewhere");
      await delay(0);
    });
    expect(
      screen.getByRole("alertdialog", { name: "Keep your changes?" })
        .textContent
    ).toContain("This draft has unsaved changes.");
    expect(router.state.location.pathname).toBe("/");
    expect(
      fetcher.mock.calls.filter(
        ([, init]) => init?.method && init.method !== "GET"
      )
    ).toStrictEqual([]);
  });

  it.each(["save", "reload", "discard"])(
    "clears pending proposal state after %s establishes a saved definition",
    async (action) => {
      const fetcher = vi.fn<
        (url: unknown, init?: RequestInit) => Promise<Response>
      >((url) =>
        Promise.resolve(
          json(url === `/v1/automations/${id}` ? committed() : { items: [] })
        )
      );
      vi.stubGlobal("fetch", fetcher);
      mount(true);
      await openProposalWithEdit();
      fireEvent.click(establishSavedControl(action));
      if (action === "save") {
        fireEvent.click(screen.getByRole("button", { name: "Save" }));
      }
      await waitFor(() =>
        expect(
          screen.getByRole("status", { name: "Draft status" }).textContent
        ).toBe("Proposed · 4 · clean")
      );
      const requests = fetcher.mock.calls.filter(
        ([url]) => url === `/v1/automations/${id}`
      );
      expect(requests).toHaveLength(1);
      await setAutomationName("Temporary");
      await setAutomationName("Proposed");
      expect(screen.getByText("· Saved").textContent).toBe("· Saved");
      expect(
        screen.getByRole("button", { name: "Save changes" })
      ).toHaveProperty("disabled", true);
    }
  );

  it.each(["reload", "discard"])(
    "keeps edits and the original revision when %s fails, then allows retry",
    async (action) => {
      const restore = vi
        .fn<() => Promise<Response>>()
        .mockRejectedValueOnce(new Error("Saved version unavailable"))
        .mockResolvedValueOnce(json(committed()));
      vi.stubGlobal("fetch", (url: unknown) =>
        url === `/v1/automations/${id}`
          ? restore()
          : Promise.resolve(json({ items: [] }))
      );
      mount(true);
      await openProposal();
      await setAutomationName("Local edit");
      fireEvent.click(establishSavedControl(action));
      await screen.findAllByText("Could not reach Hearth.");
      expect(
        screen.getByRole("status", { name: "Draft status" }).textContent
      ).toBe("Local edit · 3 · dirty");
      expect(screen.getByLabelText("Name")).toHaveProperty(
        "value",
        "Local edit"
      );
      fireEvent.click(establishSavedControl(action));
      await screen.findByText("Proposed · 4 · clean");
      expect(screen.queryByText("Could not reach Hearth.")).toBeNull();
      expect(restore).toHaveBeenCalledTimes(2);
    }
  );

  it("guards a new Automation before any edits and discards it without loading", async () => {
    const fetcher = vi.fn<() => Promise<Response>>();
    vi.stubGlobal("fetch", fetcher);
    const router = mount();
    fireEvent.click(screen.getByText("New draft"));
    fireEvent.click(screen.getByText("Reload"));
    expect(
      screen.getByRole("status", { name: "Draft status" }).textContent
    ).toBe("New Automation ·  · dirty");
    await act(() => router.navigate("/elsewhere"));
    const dialog = screen.getByRole("alertdialog");
    expect(within(dialog).getByRole("button", { name: "Save" })).toHaveProperty(
      "disabled",
      false
    );
    fireEvent.click(within(dialog).getByRole("button", { name: "Discard" }));
    expect(router.state.location.pathname).toBe("/elsewhere");
    expect(screen.getByTestId("context").textContent).toBe("");
    expect(fetcher).not.toHaveBeenCalled();
  });

  it("discards a new Automation from the canvas without fetching", () => {
    const fetcher = vi.fn<() => Promise<Response>>(() =>
      Promise.resolve(json({ items: [] }))
    );
    vi.stubGlobal("fetch", fetcher);
    mount(true);
    fireEvent.click(screen.getByText("New draft"));
    const discard = screen.getByRole("button", { name: "Discard changes" });
    expect(screen.getByTestId("context").textContent).toContain(
      "New Automation"
    );

    // Exclude the flow's initial catalog requests.
    fetcher.mockClear();
    fireEvent.click(discard);
    expect(screen.getByTestId("context").textContent).toBe("");
    expect(discard.isConnected).toBeFalsy();
    expect(fetcher).not.toHaveBeenCalled();
  });

  it("sends a replacement save against the selected base revision", async () => {
    const fetcher = vi.fn<
      (url: unknown, init?: RequestInit) => Promise<Response>
    >((url) =>
      Promise.resolve(
        json(url === `/v1/automations/${id}` ? committed() : { items: [] })
      )
    );
    vi.stubGlobal("fetch", fetcher);
    mount(true);
    await openProposalWithEdit();
    fireEvent.click(screen.getByRole("button", { name: "Save changes" }));
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() =>
      expect(
        screen.getByRole("status", { name: "Draft status" }).textContent
      ).toBe("Proposed · 4 · clean")
    );
    const requests = fetcher.mock.calls.filter(
      ([url]) => url === `/v1/automations/${id}`
    );
    expect(requests).toHaveLength(1);
    expect(requests[0][1]).toMatchObject({
      method: "PUT",
      body: `{"expected_revision":3,"definition":${proposal.definition_json}}`,
    });
  });

  it("keeps a saved reference clean when an edit is reverted", async () => {
    vi.stubGlobal("fetch", (url: unknown) =>
      Promise.resolve(
        json(url === `/v1/automations/${id}` ? saved() : { items: [] })
      )
    );
    mount(true);
    fireEvent.click(screen.getByText("Open reference"));
    await screen.findByRole("button", { name: "Edit" });
    fireEvent.click(screen.getByRole("button", { name: "Edit" }));
    await setAutomationName("Temporary");
    expect(screen.getByText("· Unsaved changes").textContent).toBe(
      "· Unsaved changes"
    );
    await setAutomationName("Exact");
    expect(screen.getByText("· Saved").textContent).toBe("· Saved");
    expect(screen.getByRole("button", { name: "Save changes" })).toHaveProperty(
      "disabled",
      true
    );
    fireEvent.click(screen.getByText("Close draft"));
    expect(screen.queryByRole("alertdialog")).toBeNull();
    expect(screen.queryByLabelText("Name")).toBeNull();
  });

  it("uses the exact selected source/base for revisioned Save and never retries a conflict", async () => {
    const requests: RequestInit[] = [];
    vi.stubGlobal("fetch", (_url: unknown, init: RequestInit) => {
      requests.push(init);
      return Promise.resolve(json({ title: "Conflict" }, 409));
    });
    mount();
    fireEvent.click(screen.getByText("Open saved"));
    fireEvent.click(screen.getByText("Edit name"));
    fireEvent.click(screen.getByText("Persist"));
    screen.getByTitle("Name · Exact to Manual");
    fireEvent.click(screen.getByRole("button", { name: "Keep editing" }));
    fireEvent.click(screen.getByText("Persist"));
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await screen.findByRole("alert");
    expect(requests).toHaveLength(1);
    expect(requests[0].method).toBe("PUT");
    expect(requests[0].body).toBe(
      `{"expected_revision":3,"definition":${raw.replace('"Exact"', '"Manual"')}}`
    );
    expect(
      screen.getByRole("status", { name: "Draft status" }).textContent
    ).toBe("Manual · 3 · dirty");
    expect(screen.getByTestId("context").textContent).toContain(
      "9007199254740993"
    );
  });

  it("serializes rapid Save clicks into one request and adopts the authoritative new revision", async () => {
    const { promise: pending, resolve: finish } =
      Promise.withResolvers<Response>();
    const fetcher = vi.fn<() => Promise<Response>>(() => pending);
    vi.stubGlobal("fetch", fetcher);
    mount();
    fireEvent.click(screen.getByText("Open saved"));
    fireEvent.click(screen.getByText("Edit name"));
    fireEvent.click(screen.getByText("Persist"));
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    fireEvent.click(screen.getByText("Persist"));
    expect(fetcher).toHaveBeenCalledOnce();
    await act(async () => {
      finish(
        json({
          ...saved(),
          revision: 4,
          definition: { ...saved().definition, name: "Committed" },
        })
      );
      await delay(0);
    });
    await waitFor(() =>
      expect(
        screen.getByRole("status", { name: "Draft status" }).textContent
      ).toBe("Committed · 4 · clean")
    );
  });

  it("publishes the saved detail and proceeds before a failed library refresh", async () => {
    const pending = Promise.withResolvers<Automation[]>();
    const refresh = vi.fn<() => Promise<Automation[]>>(() => pending.promise);
    const fetcher = vi.fn<() => Promise<Response>>(() =>
      Promise.resolve(json(committed()))
    );
    vi.stubGlobal("fetch", fetcher);
    const router = mount(false, <Library refresh={refresh} />);
    await openProposal();
    await act(() => router.navigate("/elsewhere"));
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    fireEvent.click(
      within(
        screen.getByRole("alertdialog", { name: "Save 1 change to Exact?" })
      ).getByRole("button", { name: "Save" })
    );
    await screen.findByText("Revision 4 · success");
    expect(refresh).toHaveBeenCalledOnce();
    expect(router.state.location.pathname).toBe("/elsewhere");
    pending.reject(new Error("Library unavailable"));
    await screen.findByText("Revision 4 · error");
    expect(
      screen.getByRole("status", { name: "Draft status" }).textContent
    ).toBe("Proposed · 4 · clean");
    expect(screen.queryByRole("alert")).toBeNull();
    expect(fetcher).toHaveBeenCalledOnce();
  });

  it.each([200, 422])(
    "keeps pending navigation and ignores a late %i save after switching Core and back",
    async (status) => {
      const pending = Promise.withResolvers<Response>();
      vi.stubGlobal("fetch", () => pending.promise);
      const refresh = vi.fn<() => Promise<Automation[]>>(() =>
        Promise.resolve([committed()])
      );
      const router = mount(false, <Library refresh={refresh} />);
      await openProposal();
      await act(() => router.navigate("/elsewhere"));
      const save = screen.getByRole("button", { name: "Save" });
      fireEvent.click(save);
      fireEvent.click(
        within(
          screen.getByRole("alertdialog", { name: "Save 1 change to Exact?" })
        ).getByRole("button", { name: "Save" })
      );
      act(() => {
        setBaseUrl("https://other.example");
        setBaseUrl("");
      });
      const failure = {
        title: "Invalid Automation",
        diagnostics: [{ code: "invalid_name", path: "/definition/name" }],
      };
      await act(async () => {
        pending.resolve(json(status === 200 ? committed() : failure, status));
        await delay(0);
      });
      expect(router.state.location.pathname).toBe("/");
      expect(screen.getByRole("alertdialog").textContent).not.toContain(
        "invalid_name"
      );
      expect(screen.queryByRole("alert")).toBeNull();
      fireEvent.click(screen.getByRole("button", { name: "Stay" }));
      expect(
        screen.getByRole("status", { name: "Draft status" }).textContent
      ).toBe("Proposed · 3 · dirty");
      expect(refresh).not.toHaveBeenCalled();
    }
  );

  it("invalidates automatic replacements after manual edits or a target/base mismatch", () => {
    mount();
    fireEvent.click(screen.getByText("Open saved"));
    fireEvent.click(screen.getByText("Start turn"));
    fireEvent.click(screen.getByText("Receive different target"));
    expect(
      screen.getByRole("status", { name: "Draft status" }).textContent
    ).toBe("Exact · 3 · clean");
    fireEvent.click(screen.getByText("Receive proposal"));
    expect(
      screen.getByRole("status", { name: "Draft status" }).textContent
    ).toBe("Proposed · 3 · dirty");
    fireEvent.click(screen.getByText("Edit name"));
    fireEvent.click(screen.getByText("Receive proposal"));
    expect(
      screen.getByRole("status", { name: "Draft status" }).textContent
    ).toBe("Manual · 3 · dirty");
  });

  it("keeps invalid edits and route navigation under the same blocker", async () => {
    const fetcher = vi.fn<() => Promise<Response>>();
    vi.stubGlobal("fetch", fetcher);
    const router = mount();
    fireEvent.click(screen.getByText("Open saved"));
    fireEvent.click(screen.getByText("Invalidate"));
    fireEvent.click(screen.getByText("Persist"));
    expect(fetcher).not.toHaveBeenCalled();
    await act(async () => {
      void router.navigate("/elsewhere");
      await delay(0);
    });
    const dialog = await screen.findByRole("alertdialog");
    expect(within(dialog).getByRole("button", { name: "Save" })).toHaveProperty(
      "disabled",
      true
    );
    fireEvent.click(within(dialog).getByRole("button", { name: "Stay" }));
    expect(router.state.location.pathname).toBe("/");
    expect(
      screen.getByRole("status", { name: "Draft status" }).textContent
    ).toBe("Exact · 3 · clean");
  });

  it("makes an ambiguous create recoverable without automatically sending it again", async () => {
    const fetcher = vi.fn<
      (url: unknown, init?: RequestInit) => Promise<Response>
    >(() => Promise.reject(new Error("Connection lost")));
    vi.stubGlobal("fetch", fetcher);
    mount();
    fireEvent.click(screen.getByText("New draft"));
    fireEvent.click(screen.getByText("Persist"));
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toBe(
      "Hearth could not confirm whether the Automation was saved. Check the Automation library before trying again."
    );
    expect(fetcher).toHaveBeenCalledOnce();
    expect(
      screen.getByRole("status", { name: "Draft status" }).textContent
    ).toContain("New Automation");
  });

  it.each([
    [200, "<html>Private proxy error</html>"],
    [200, `{"definition":${raw}}`],
    [502, "<html>Private proxy error</html>"],
  ] as const)(
    "keeps the draft and avoids replay after an unreadable HTTP %i save: %s",
    async (status, body) => {
      const fetcher = vi.fn<() => Promise<Response>>(() =>
        Promise.resolve(new Response(body, { status }))
      );
      vi.stubGlobal("fetch", fetcher);
      const refresh = vi.fn<() => Promise<Automation[]>>(() =>
        Promise.resolve([committed()])
      );
      mount(false, <Library refresh={refresh} />);
      await openProposal();
      fireEvent.click(screen.getByText("Persist"));
      fireEvent.click(screen.getByRole("button", { name: "Save" }));
      const alert = await screen.findByRole("alert");
      const code = status === 502 ? " (HTTP 502)" : "";
      expect(alert.textContent).toBe(
        `Hearth could not confirm whether the Automation was saved${code}. Check the Automation library before trying again.`
      );
      expect(
        screen.getByRole("status", { name: "Draft status" }).textContent
      ).toBe("Proposed · 3 · dirty");
      expect(screen.getByText("Revision 3 · success")).toBeTruthy();
      expect(refresh).not.toHaveBeenCalled();
      expect(fetcher).toHaveBeenCalledOnce();
    }
  );

  it("does not replace edits made while a saved reference is loading", async () => {
    const { promise: pending, resolve: finish } =
      Promise.withResolvers<Response>();
    vi.stubGlobal("fetch", () => pending);
    mount();
    fireEvent.click(screen.getByText("Open saved"));
    fireEvent.click(screen.getByText("Open reference"));
    fireEvent.click(screen.getByText("Edit name"));
    await act(async () => {
      finish(json(saved()));
      await delay(0);
    });
    expect(
      screen.getByRole("status", { name: "Draft status" }).textContent
    ).toBe("Manual · 3 · dirty");
  });
});
