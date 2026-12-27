import assert from "node:assert/strict";

import { chromium } from "playwright";
import type { Locator, Page } from "playwright";

import { resolveChromium } from "./storybook-browser";

const [core, dashboardId, entityId] = process.argv.slice(2);
const { origin: baseURL, hostname, protocol } = new URL(core);
assert.ok(
  (core === baseURL || core === `${baseURL}/`) &&
    (protocol === "http:" || protocol === "https:") &&
    (hostname === "[::1]" || /^127(?:\.\d{1,3}){3}$/u.test(hostname)),
  "Expected a numeric loopback HTTP(S) origin"
);
const dashboard = `/#/dashboards/${dashboardId}`;
const entity = `/v1/entities/${entityId}`;

const submit = async (
  page: Page,
  name: string,
  path: string,
  method = "POST",
  scope: Locator | Page = page
) => {
  const [response] = await Promise.all([
    page.waitForResponse(
      (r) =>
        new URL(r.url()).pathname === path && r.request().method() === method
    ),
    scope.getByRole("button", { name, exact: true }).click(),
  ]);
  assert.ok(response.ok(), `${method} ${path}: ${await response.text()}`);
  return response.json();
};

const read = async (page: Page, path: string) => {
  assert.equal(new URL(path, baseURL).origin, baseURL);
  const response = await page.request.get(path, {
    failOnStatusCode: true,
    maxRedirects: 0,
  });
  return response.json();
};

const checkInstall = async (page: Page) => {
  const href = await page.locator('link[rel="manifest"]').getAttribute("href");
  assert.ok(href, "Missing manifest link");
  const manifest = await read(page, new URL(href, page.url()).href);
  assert.equal(manifest.display, "standalone");
  assert.equal(manifest.start_url, "/");

  await page
    .locator('link[rel="apple-touch-icon"]')
    .evaluate(async (link: HTMLLinkElement) => {
      const icon = new Image();
      icon.src = link.href;
      await icon.decode();
    });
};

const checkLandscape = async (page: Page) => {
  const portrait = page.viewportSize();
  assert.ok(portrait);
  const { height: width, width: height } = portrait;
  const insets = { left: 47, right: 47 };
  const session = await page.context().newCDPSession(page);
  try {
    await session.send("Emulation.setSafeAreaInsetsOverride", { insets });
    await page.setViewportSize({ width, height });
    await page
      .getByRole("button", { name: "Recent conversation history", exact: true })
      .waitFor();
    const nav = page.getByRole("navigation", { name: "Main navigation" });
    await nav.waitFor();
    await Promise.all(
      [nav, page.getByRole("main")].map(async (region) => {
        const box = await region.boundingBox();
        assert.ok(box, `Missing ${region}`);
        assert.ok(
          box.x >= insets.left && box.x + box.width <= width - insets.right,
          `${region} outside landscape safe area: ${JSON.stringify(box)}`
        );
      })
    );
  } finally {
    await session.send("Emulation.setSafeAreaInsetsOverride", { insets: {} });
    await session.detach();
    await page.setViewportSize(portrait);
  }
};

const checkPhoneNavigation = async (page: Page) => {
  await page.goto("/#/obsolete/bookmark");
  await page.getByRole("alert").filter({ hasText: "Page not found" }).waitFor();
  const focused = page.locator(":focus");
  const home = page.getByRole("link", { name: "Go home" });
  await home.press("Shift+Tab");
  await page.keyboard.press("Tab");
  await home.and(focused).waitFor();
  await page.keyboard.press("Enter");
  const composer = page.getByRole("textbox", { name: "Ask Hearth" });
  await page.waitForURL("/#/");
  await composer.waitFor();

  const menu = page.getByRole("button", { name: "Open navigation" });
  const close = page.getByRole("button", { name: "Close navigation" });
  await menu.press("Enter");
  await close.and(focused).waitFor();
  await page.keyboard.press("Tab");
  await page
    .getByRole("button", { name: "New conversation" })
    .and(focused)
    .waitFor();
  await page.keyboard.press("Shift+Tab");
  await close.and(focused).waitFor();
  await page.keyboard.press("Escape");
  await menu.and(focused).waitFor();
  await close.waitFor({ state: "hidden" });

  await page.keyboard.press("Enter");
  await close.and(focused).waitFor();
  await page.getByRole("link", { name: "Automations" }).press("Enter");
  await page.waitForURL("/#/automations");
  await page
    .getByRole("heading", { name: "Automations", exact: true })
    .waitFor();
  await page.goBack();
  await page.waitForURL("/#/");
  await composer.waitFor();
};

const power = { name: "Office light power" };
const waitForOff = (page: Page) =>
  page
    .getByRole("switch", { ...power, checked: false })
    .getByText("Off", { exact: true })
    .waitFor();

const checkDashboard = async (page: Page) => {
  await page.goto(dashboard);
  const view = page.getByRole("region", { name: "View canvas" });
  await waitForOff(page);
  const [response] = await Promise.all([
    page.waitForResponse(`${entity}/commands`),
    view.getByRole("switch", power).click(),
  ]);
  const command = await response.json();
  assert.equal(command.status, "satisfied");
  assert.ok(command.observation_id);
  const { state } = await read(page, entity);
  assert.equal(state.observation_id, command.observation_id);
  assert.equal(state.canonical, true);
  const on = view
    .getByRole("switch", { ...power, checked: true })
    .getByText("On", { exact: true });
  await on.waitFor();

  await view.getByRole("button", { name: "Edit", exact: true }).click();
  const title = "Office lighting";
  await view.getByRole("textbox", { name: "Dashboard title" }).fill(title);
  await view.getByRole("button", { name: "Save changes" }).click();
  const revision = view.getByText("Dashboard · revision 2");
  await revision.waitFor();
  await page.reload();
  await revision.waitFor();
  await view.getByRole("heading", { name: title }).waitFor();
  await on.waitFor();
};

const checkDraftConflict = async (page: Page) => {
  const collection = "/v1/dashboards";
  const source = await read(page, `${collection}/${dashboardId}`);
  const initial = { ...source.definition, title: "Draft test" };
  const created = await page.request.post(collection, {
    data: { definition: initial },
    failOnStatusCode: true,
    maxRedirects: 0,
  });
  const { id, revision } = await created.json();
  assert.equal(revision, 1);
  assert.notEqual(id, dashboardId);
  const path = `${collection}/${id}`;
  await page.goto(`/#/dashboards/${id}`);
  const view = page.getByRole("region", { name: "View canvas" });
  await view.getByRole("heading", { name: initial.title }).waitFor();
  const writes: string[] = [];
  page.on("request", (request) => {
    const method = request.method();
    const { pathname } = new URL(request.url());
    // ToggleTile reads the selected Entity's timeline via POST.
    if (method === "POST" && pathname === `${entity}/state/changes`) {
      return;
    }
    if (!["GET", "HEAD", "OPTIONS"].includes(method)) {
      writes.push(`${method} ${pathname}`);
    }
  });
  await view.getByRole("button", { name: "Edit", exact: true }).click();
  const title = view.getByRole("textbox", { name: "Dashboard title" });
  const draft = "Unsaved local title";
  await title.fill(draft);
  await title.blur();
  const beforeUpdate = await read(page, path);
  assert.deepEqual(beforeUpdate.definition, initial);

  // APIRequestContext writes independently of the page's request events.
  const definition = { ...initial, title: "Saved elsewhere" };
  const update = await page.request.put(path, {
    data: { expected_revision: revision, definition },
    failOnStatusCode: true,
    maxRedirects: 0,
  });
  const updated = await update.json();
  assert.equal(updated.revision, 2);
  assert.equal(await title.inputValue(), draft);
  assert.deepEqual(writes, []);

  const [conflict] = await Promise.all([
    page.waitForResponse(
      (r) =>
        new URL(r.url()).pathname === path && r.request().method() === "PUT"
    ),
    view.getByRole("button", { name: "Save changes" }).click(),
  ]);
  assert.equal(conflict.status(), 409);
  const attempted = conflict.request().postDataJSON();
  assert.equal(attempted.expected_revision, revision);
  assert.equal(attempted.definition.title, draft);
  await view
    .getByRole("alert")
    .filter({ hasText: "This dashboard changed elsewhere." })
    .waitFor();
  assert.equal(await title.inputValue(), draft);
  const edited = "Still editing locally";
  await title.fill(edited);
  await title.blur();
  assert.equal(await title.inputValue(), edited);
  const saved = await read(page, path);
  assert.equal(saved.revision, 2);
  assert.deepEqual(saved.definition, definition);
  assert.deepEqual(writes, [`PUT ${path}`]);
};

const editAutomation = async (page: Page, value: boolean) => {
  await page.getByLabel(/^When:/u).click();
  const name = "Edit the whole Automation as JSON";
  await page.getByText(name, { exact: true }).click();
  await page.getByRole("textbox", { name }).fill(
    JSON.stringify({
      name: "Office light control",
      enabled: false,
      triggers: [],
      steps: [
        {
          kind: "command",
          id: "power",
          entity_id: entityId,
          operation: "set",
          parameters: { value },
        },
      ],
    })
  );
  await page.getByRole("button", { name: "Apply", exact: true }).click();
};

const checkAutomation = async (page: Page) => {
  await page.goto("/#/development/automations");
  await page.getByRole("link", { name: "New Automation" }).click();
  await page.waitForURL("/#/automations/new");
  await editAutomation(page, true);
  const created = await submit(page, "Save", "/v1/automations");
  assert.equal(created.revision, 1);
  await page.waitForURL(`/#/automations/${created.id}`);
  await page.reload();

  const path = `/v1/automations/${created.id}`;
  await page.getByRole("button", { name: "Edit", exact: true }).click();
  await editAutomation(page, false);
  await page.getByRole("button", { name: "Save", exact: true }).click();
  const dialog = page.getByRole("alertdialog", {
    name: "Save 1 change to Office light control?",
  });
  await dialog.getByText(/^Action \(.+\) · Turn on to Turn off$/u).waitFor();
  const saved = await submit(page, "Save", path, "PUT", dialog);
  assert.equal(saved.revision, 2);
  const started = await submit(page, "Run now", `${path}/runs`);
  await page
    .locator('[data-slot="flow-run-summary"]')
    .filter({ hasText: "Finished" })
    .waitFor();
  const { run } = await read(page, `${path}/history/${started.id}`);
  assert.equal(run.revision, 2);
  assert.equal(run.status, "succeeded");
  const [{ evidence }] = run.executions;
  assert.equal(evidence.command_outcome, "satisfied");
  const command = await read(
    page,
    `/v1/commands/${evidence.verified_command_id}`
  );
  assert.equal(command.id, evidence.verified_command_id);
  assert.equal(command.entity_id, entityId);
  assert.equal(command.status, "satisfied");
  assert.ok(command.outcome_observation_id);
  const { state } = await read(page, entity);
  assert.equal(state.observation_id, command.outcome_observation_id);
  assert.equal(state.canonical, false);
  await page.goto(dashboard);
  await waitForOff(page);
};

const homeGestures = async (page: Page) => {
  await page.getByRole("textbox", { name: "Ask Hearth" }).waitFor();
  return page.evaluate(() => {
    const { touchAction, overscrollBehaviorY, overflow } = getComputedStyle(
      document.documentElement
    );
    return {
      standalone: matchMedia("(display-mode: standalone)").matches,
      touchAction,
      overscrollBehaviorY,
      overflow,
    };
  });
};

const checkHomeGestures = async (url: string) => {
  const context = await chromium.launchPersistentContext("", {
    channel: "chromium",
    executablePath: resolveChromium(),
    args: [`--app=${url}`],
    ignoreDefaultArgs: ["about:blank"],
    viewport: { width: 390, height: 844 },
  });
  try {
    const [app] = context.pages();
    const tab = await context.newPage();
    await tab.goto(url);
    const browser = await homeGestures(tab);
    assert.equal(browser.standalone, false);
    assert.equal(browser.touchAction, "auto");
    assert.equal(browser.overscrollBehaviorY, "auto");
    assert.equal(browser.overflow, "visible");
    assert.deepEqual(await homeGestures(app), {
      standalone: true,
      touchAction: "pan-x pan-y",
      overscrollBehaviorY: "none",
      overflow: "hidden",
    });
  } finally {
    await context.close();
  }
};

await checkHomeGestures(new URL("/#/", baseURL).href);
const browser = await chromium.launch({ executablePath: resolveChromium() });
try {
  const page = await browser.newPage({
    baseURL,
    viewport: { width: 390, height: 844 },
  });
  page.setDefaultTimeout(15_000);
  try {
    await checkPhoneNavigation(page);
    await checkInstall(page);
    await checkLandscape(page);
    await page.goto("about:blank");
    await page.setViewportSize({ width: 1280, height: 800 });
    await checkDashboard(page);
    await checkAutomation(page);
    await checkDraftConflict(page);
  } catch (error) {
    const snapshot = await page
      .locator("body")
      .ariaSnapshot()
      .catch(() => "Page snapshot unavailable");
    console.error(snapshot);
    throw error;
  }
} finally {
  await browser.close();
}
