import { z } from "zod";

export const storyIndex = z
  .object({
    entries: z.record(
      z.string(),
      z.object({
        id: z.string(),
        type: z.string(),
        tags: z.array(z.string()),
        importPath: z.string(),
      })
    ),
  })
  .transform(({ entries }) =>
    Object.values(entries).filter((entry) => entry.type === "story")
  );

type Stories = z.infer<typeof storyIndex>;

export const skippedStoryTags = ["needs-work"];

export const checkManifestCoverage = (stories: Stories, ids: Set<string>) => {
  // Storybook resolves !manifest by removing the inherited manifest tag.
  const eligible = stories.filter((story) => story.tags.includes("manifest"));
  if (eligible.length === 0) {
    throw new Error("Storybook indexed no manifest-eligible stories");
  }
  const missing = eligible.filter((story) => !ids.has(story.id));
  if (missing.length > 0) {
    throw new Error(
      `Missing agent manifest stories: ${missing.map((story) => story.id).join(", ")}`
    );
  }
};

export const checkProjectCoverage = (
  stories: Stories,
  files: { file: string; project: string }[]
) => {
  const eligible = new Set(
    stories
      .filter(
        ({ tags }) =>
          tags.includes("test") &&
          !skippedStoryTags.some((tag) => tags.includes(tag))
      )
      .map((story) => story.importPath)
  );
  const collected = Map.groupBy(files, ({ file }) => file);
  const projects = new Set<string>();
  for (const file of eligible) {
    const expected = file.startsWith("./src/app-stories/")
      ? "storybook-application"
      : "storybook";
    const matches = collected.get(file) ?? [];
    if (matches.length !== 1 || matches[0].project !== expected) {
      const actual = matches.map(({ project }) => project).join(", ");
      throw new Error(
        `${file}: expected exactly once in ${expected}, collected in ${actual || "no project"}`
      );
    }
    projects.add(expected);
  }
  for (const project of ["storybook", "storybook-application"]) {
    if (!projects.has(project)) {
      throw new Error(`${project}: no test-eligible story files`);
    }
  }
};
