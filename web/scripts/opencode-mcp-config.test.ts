import { existsSync, mkdtempSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";

import { afterEach, describe, expect, it } from "vitest";

import { addMcpServer, removeMcpServer } from "./opencode-mcp-config.ts";

describe("shared OpenCode MCP config", () => {
  const directories: string[] = [];

  afterEach(() => {
    for (const directory of directories.splice(0)) {
      rmSync(directory, { recursive: true, force: true });
    }
  });

  const configFile = () => {
    const directory = mkdtempSync(path.join(tmpdir(), "hearth-opencode-"));
    directories.push(directory);
    return path.join(directory, ".opencode/opencode.json");
  };

  it("keeps each server's entry when another server starts or stops", () => {
    const file = configFile();
    addMcpServer("hearth-storybook", "http://127.0.0.1:6016/mcp", file);
    addMcpServer("hearth-jaeger", "http://127.0.0.1:16686/api/ai/mcp/", file);
    const servers = () => JSON.parse(readFileSync(file, "utf-8")).mcp.servers;
    expect(Object.keys(servers())).toStrictEqual([
      "hearth-storybook",
      "hearth-jaeger",
    ]);

    removeMcpServer("hearth-jaeger", file);
    expect(Object.keys(servers())).toStrictEqual(["hearth-storybook"]);

    removeMcpServer("hearth-storybook", file);
    removeMcpServer("hearth-storybook", file);
    expect(existsSync(file)).toBeFalsy();
  });
});
