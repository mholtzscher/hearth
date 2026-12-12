import { describe, expect, it } from "vitest";

import {
  checkManifestCoverage,
  checkProjectCoverage,
  storyIndex,
} from "./storybook-coverage.ts";

const component = {
  file: "./src/button.stories.ts",
  project: "storybook",
};
const application = {
  file: "./src/app-stories/session.stories.tsx",
  project: "storybook-application",
};
const button = {
  id: "button--default",
  type: "story",
  importPath: component.file,
  tags: ["manifest", "test"],
};
const stories = storyIndex.parse({
  entries: {
    [button.id]: button,
    "button--docs": { ...button, id: "button--docs", type: "docs" },
    "button--busy": { ...button, id: "button--busy", tags: ["test"] },
    "example--only": {
      ...button,
      id: "example--only",
      importPath: "./src/example.stories.tsx",
      tags: ["dev"],
    },
    "session--new": {
      ...button,
      id: "session--new",
      importPath: application.file,
      tags: ["test"],
    },
  },
});

describe("Storybook coverage", () => {
  it("ignores docs and manifest opt-outs but still discovers their test files", () => {
    expect(() =>
      checkManifestCoverage(stories, new Set([button.id]))
    ).not.toThrow();
    expect(() =>
      checkProjectCoverage(stories, [component, application])
    ).not.toThrow();
  });

  it("names missing snippets even if another story replaced them", () => {
    expect(() => checkManifestCoverage(stories, new Set(["other"]))).toThrow(
      button.id
    );
    expect(() => checkManifestCoverage([], new Set())).toThrow(
      "no manifest-eligible stories"
    );
  });

  it("rejects missing, overlapping and misassigned files", () => {
    const misplaced = { ...application, project: component.project };
    for (const files of [
      [component],
      [component, application, misplaced],
      [component, misplaced],
    ]) {
      expect(() => checkProjectCoverage(stories, files)).toThrow(
        application.file
      );
    }
  });

  it("rejects a project with no eligible stories", () => {
    expect(() => checkProjectCoverage([button], [component])).toThrow(
      "storybook-application: no test-eligible story files"
    );
  });

  it("requires a runnable story even when Vitest collects the skipped file", () => {
    const skipped = {
      ...button,
      id: "session--draft",
      importPath: application.file,
      tags: ["test", "needs-work"],
    };
    expect(() =>
      checkProjectCoverage([button, skipped], [component, application])
    ).toThrow("storybook-application: no test-eligible story files");
    expect(() =>
      checkProjectCoverage([...stories, skipped], [component, application])
    ).not.toThrow();
  });
});
