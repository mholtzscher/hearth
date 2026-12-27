import { readFile } from "node:fs/promises";
import path from "node:path";

import { createVitest, parseCLI } from "vitest/node";
import { z } from "zod";

import pkg from "../package.json" with { type: "json" };
import {
  checkManifestCoverage,
  checkProjectCoverage,
  storyIndex,
} from "./storybook-coverage.ts";

const root = path.resolve(import.meta.dirname, "..");
const manifestPath =
  process.argv[2] ??
  path.join(root, "storybook-static/manifests/components.json");
const indexPath = path.resolve(path.dirname(manifestPath), "../index.json");
const stories = storyIndex.parse(
  JSON.parse(await readFile(indexPath, "utf-8"))
);

const manifest = z
  .object({
    components: z.record(
      z.string(),
      z.object({
        error: z
          .object({ name: z.string().optional(), message: z.string() })
          .optional(),
        reactDocgenTypescript: z
          .object({ props: z.record(z.string(), z.unknown()) })
          .optional(),
        stories: z.array(
          z.object({
            id: z.string(),
            snippet: z.string().trim().min(1),
            warning: z.string().optional(),
            error: z.unknown().optional(),
          })
        ),
      })
    ),
  })
  .parse(JSON.parse(await readFile(manifestPath, "utf-8")));

const components = Object.entries(manifest.components);
// These routed pages take no props, so docgen emits no prop metadata. Keep the
// exception explicit: every reusable component must still publish its API.
const parameterlessPages = new Set([
  "pages-adapterspage",
  "pages-automations-library",
  "pages-automations-page",
  "pages-commandspage",
  "pages-dashboardlibrary",
  "pages-entitiespage",
  "pages-devicefactspage",
  "pages-devicespage",
  "pages-entitydetailpage",
]);
if (components.length === 0) {
  throw new Error("Storybook published no component documentation");
}
const ids = new Set<string>();
for (const [id, component] of components) {
  if (component.stories.length === 0) {
    throw new Error(`${id}: no story snippets in the agent manifest`);
  }
  const noPropsPage = parameterlessPages.has(id);
  if (
    component.error &&
    !(
      noPropsPage &&
      component.error.name === "react-docgen-typescript found no component docs"
    )
  ) {
    throw new Error(`${id}: ${component.error.message}`);
  }
  if (
    !noPropsPage &&
    (!component.reactDocgenTypescript ||
      Object.keys(component.reactDocgenTypescript.props).length === 0)
  ) {
    throw new Error(
      `${id}: component props are missing from the agent manifest`
    );
  }
  for (const story of component.stories) {
    ids.add(story.id);
    if (story.error !== undefined) {
      throw new Error(`${story.id}: story extraction failed`);
    }
    if (story.warning) {
      throw new Error(`${story.id}: ${story.warning}`);
    }
  }
}
checkManifestCoverage(stories, ids);

// Use the CLI's resolved files, including Storybook's globs and project
// exclusions, without launching Chromium.
const { options, filter } = parseCLI(pkg.scripts["test-storybook"]);
// Unlike the CLI, createVitest doesn't set VITEST. Without it the Storybook
// plugin opts out before it can register the story globs.
process.env.VITEST = "true";
const vitest = await createVitest({ ...options, root, watch: false });
try {
  const specs = await vitest.globTestSpecifications(filter);
  checkProjectCoverage(
    stories,
    specs.map(({ moduleId, project }) => ({
      file: `./${path.relative(root, moduleId).split(path.sep).join("/")}`,
      project: project.name.split(" (")[0],
    }))
  );
} finally {
  await vitest.close();
}

const pageCount = components.filter(([id]) =>
  parameterlessPages.has(id)
).length;
console.log(
  `Verified ${components.length - pageCount} component APIs, ${pageCount} parameterless pages, and ${components.reduce((count, [, component]) => count + component.stories.length, 0)} story snippets.`
);
