import {
  existsSync,
  mkdirSync,
  readFileSync,
  rmSync,
  writeFileSync,
} from "node:fs";
import path from "node:path";

// Worktree-local servers share the ignored .opencode/opencode.json, so each
// writer adds or removes only its own entry.

const root = path.resolve(import.meta.dirname, "../..");
export const opencodeConfigFile = path.join(root, ".opencode/opencode.json");

interface McpServer {
  type: string;
  url: string;
  oauth?: boolean;
  headers?: Record<string, string>;
}

interface OpencodeConfig {
  $schema?: string;
  mcp?: { servers?: Record<string, McpServer> };
  [key: string]: unknown;
}

const readConfig = (file: string): OpencodeConfig =>
  existsSync(file)
    ? (JSON.parse(readFileSync(file, "utf-8")) as OpencodeConfig)
    : { $schema: "https://opencode.ai/config.json" };

const writeConfig = (file: string, config: OpencodeConfig) => {
  mkdirSync(path.dirname(file), { recursive: true });
  writeFileSync(file, `${JSON.stringify(config, null, 2)}\n`);
};

// Headers mark a server that authenticates with a static token, so OAuth
// discovery is turned off for it.
export const addMcpServer = (
  name: string,
  url: string,
  file = opencodeConfigFile,
  headers?: Record<string, string>
) => {
  const config = readConfig(file);
  const server: McpServer = headers
    ? { headers, oauth: false, type: "remote", url }
    : { type: "remote", url };
  const servers = { ...config.mcp?.servers, [name]: server };
  writeConfig(file, { ...config, mcp: { ...config.mcp, servers } });
};

// Removes the entry, and the file once no server or other setting remains.
export const removeMcpServer = (name: string, file = opencodeConfigFile) => {
  if (!existsSync(file)) {
    return;
  }
  const config = readConfig(file);
  const servers = Object.fromEntries(
    Object.entries(config.mcp?.servers ?? {}).filter(([key]) => key !== name)
  );
  const { $schema: _schema, mcp: _mcp, ...rest } = config;
  if (Object.keys(servers).length === 0 && Object.keys(rest).length === 0) {
    rmSync(file, { force: true });
    return;
  }
  writeConfig(file, { ...config, mcp: { ...config.mcp, servers } });
};

const usage = "usage: opencode-mcp-config.ts add <name> <url> | remove <name>";

const main = (args: string[]) => {
  const [action, name, url] = args;
  if (action === "add" && name && url) {
    addMcpServer(name, url);
    console.log(`MCP ${name}: ${url}`);
    console.log(`MCP config: ${path.relative(root, opencodeConfigFile)}`);
    return;
  }
  if (action === "remove" && name) {
    removeMcpServer(name);
    return;
  }
  console.error(usage);
  process.exitCode = 2;
};

if (process.argv[1] === import.meta.filename) {
  main(process.argv.slice(2));
}
