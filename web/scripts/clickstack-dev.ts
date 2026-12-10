import { mkdirSync, rmSync, writeFileSync } from "node:fs";
import path from "node:path";

import { addMcpServer, removeMcpServer } from "./opencode-mcp-config.ts";

// Bootstraps this worktree's disposable ClickStack container: registers the
// single local account, then records the ingestion key for the simulator
// daemons and the MCP access key for OpenCode. The container is ephemeral, so
// every start registers again.

const root = path.resolve(import.meta.dirname, "../..");
export const stateDirectory = path.join(root, ".data/clickstack");
export const otlpHeadersFile = path.join(stateDirectory, "otlp-headers");
export const mcpServerName = "hearth-clickstack";

// Local-only credentials for a loopback container that holds simulator data.
export const localAccount = {
  email: "agent@hearth.local",
  password: "Hearth-local-dev-1!",
};

const sessionCookie = (response: Response): string => {
  const cookie = response.headers
    .getSetCookie()
    .find((value) => value.startsWith("connect.sid="));
  if (!cookie) {
    throw new Error("ClickStack login returned no session cookie.");
  }
  return cookie.split(";")[0] ?? cookie;
};

// ClickStack marks its session cookie Secure when its frontend URL is HTTPS,
// such as behind Tailscale serve, and sends it only to requests that arrived
// over HTTPS. Declaring the forwarded protocol keeps loopback logins working.
const forwardedHTTPS = { "X-Forwarded-Proto": "https" };

const readJSON = async <T>(url: string, cookie: string): Promise<T> => {
  const response = await fetch(url, { headers: { ...forwardedHTTPS, cookie } });
  if (!response.ok) {
    throw new Error(`${url} returned ${response.status}.`);
  }
  return (await response.json()) as T;
};

export const bootstrap = async (port: number) => {
  // Session cookies are issued for the localhost domain.
  const base = `http://localhost:${port}/api`;
  const body = JSON.stringify({
    ...localAccount,
    confirmPassword: localAccount.password,
  });
  const headers = { ...forwardedHTTPS, "Content-Type": "application/json" };
  const registered = await fetch(`${base}/register/password`, {
    body,
    headers,
    method: "POST",
  });
  if (!(registered.ok || registered.status === 409)) {
    throw new Error(`ClickStack registration returned ${registered.status}.`);
  }
  const login = await fetch(`${base}/login/password`, {
    body,
    headers,
    method: "POST",
    redirect: "manual",
  });
  const cookie = sessionCookie(login);
  const me = await readJSON<{ accessKey: string }>(`${base}/me`, cookie);
  const team = await readJSON<{ apiKey: string }>(`${base}/team`, cookie);

  mkdirSync(stateDirectory, { recursive: true });
  writeFileSync(otlpHeadersFile, `authorization=${team.apiKey}\n`, {
    mode: 0o600,
  });
  addMcpServer(mcpServerName, `http://127.0.0.1:${port}/api/mcp`, undefined, {
    Authorization: `Bearer ${me.accessKey}`,
  });
  console.log(`ClickStack UI: http://localhost:${port}/`);
  console.log(`Login: ${localAccount.email} / ${localAccount.password}`);
  console.log(`MCP ${mcpServerName}: http://127.0.0.1:${port}/api/mcp`);
};

export const teardown = () => {
  removeMcpServer(mcpServerName);
  rmSync(stateDirectory, { force: true, recursive: true });
};

const main = async (args: string[]) => {
  const [action, port] = args;
  if (action === "bootstrap" && port && /^\d+$/u.test(port)) {
    await bootstrap(Number(port));
    return;
  }
  if (action === "teardown") {
    teardown();
    return;
  }
  console.error("usage: clickstack-dev.ts bootstrap <port> | teardown");
  process.exitCode = 2;
};

if (process.argv[1] === import.meta.filename) {
  await main(process.argv.slice(2));
}
