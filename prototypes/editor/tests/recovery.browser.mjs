import { test, after, before } from "node:test";
import assert from "node:assert/strict";
import { spawn, execFileSync } from "node:child_process";
import { mkdtemp, rm } from "node:fs/promises";
import { join, resolve } from "node:path";
import { setTimeout as delay } from "node:timers/promises";
const { chromium } = await import(
  process.env.PLAYWRIGHT_MODULE || "playwright-core"
);
const origin = "http://127.0.0.1:8791";
let server, browser, dir;
const go = process.env.GO_BINARY || "/Users/grejo.j/.gvm/gos/go1.25.5/bin/go";
function start() {
  server = spawn(
    join(dir, "server"),
    ["-port", "8791", "-state", join(dir, "state.json")],
    {
      cwd: resolve("../.."),
      env: {
        ...process.env,
        GOCACHE: "/private/tmp/mindmax-go-cache",
        GOMODCACHE: "/private/tmp/mindmax-go-mod-cache",
      },
      stdio: "ignore",
    },
  );
}
async function ready() {
  for (let i = 0; i < 150; i++) {
    if (server.exitCode !== null)
      throw Error("Scratch server exited before becoming ready");
    try {
      if (
        (
          await fetch(origin + "/api/health", {
            signal: AbortSignal.timeout(1000),
          })
        ).ok
      )
        return;
    } catch {}
    await delay(200);
  }
  throw Error("Server failed to start on port 8791");
}
async function stop() {
  if (server.exitCode === null) {
    server.kill("SIGTERM");
    await new Promise((r) => server.once("exit", r));
  }
}
before(async () => {
  try {
    await fetch(origin + "/api/health", { signal: AbortSignal.timeout(1000) });
    throw Error("Port 8791 is already in use");
  } catch (error) {
    if (
      error.name === "TimeoutError" ||
      error.message === "Port 8791 is already in use"
    )
      throw Error("Port 8791 is already in use or unresponsive");
  }
  dir = await mkdtemp(join("/private/tmp", "mindmax-recovery-"));
  execFileSync(
    go,
    ["build", "-o", join(dir, "server"), "./prototypes/server"],
    {
      cwd: resolve("../.."),
      env: {
        ...process.env,
        GOCACHE: "/private/tmp/mindmax-go-cache",
        GOMODCACHE: "/private/tmp/mindmax-go-mod-cache",
      },
    },
  );
  start();
  await ready();
  browser = await chromium.launch({
    headless: true,
    executablePath:
      process.env.CHROME_PATH ||
      "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
  });
});
after(async () => {
  await browser?.close();
  if (server) await stop();
  if (dir) await rm(dir, { recursive: true, force: true });
});
async function page(context) {
  const p = await context.newPage();
  await p.goto(origin);
  await p.getByText("Your notes start here.").waitFor();
  return p;
}
async function status(p, text) {
  await p.getByRole("status").getByText(text, { exact: false }).waitFor();
}
async function edit(p, title, body) {
  await p.getByLabel("Note title").fill(title);
  await p.getByLabel("Note body").fill(body);
  await status(p, "Saved on device");
}
async function sync(p) {
  await p.getByRole("button", { name: "Sync", exact: true }).click();
}
async function newNote(p, title, body) {
  await p.getByRole("button", { name: "New note" }).first().click();
  await edit(p, title, body);
}
async function conflict(a, b, label) {
  await newNote(a, label, "base");
  await sync(a);
  await status(a, "Saved to server");
  await b.getByRole("button", { name: "Load server notes" }).click();
  await b.getByRole("button", { name: label, exact: true }).click();
  await edit(b, label, "server edit");
  await sync(b);
  await status(b, "Saved to server");
  await edit(a, label, "device edit");
  await sync(a);
  await a.getByText("Review conflicting changes").waitFor();
  await a.reload();
  await a.getByRole("button", { name: label + " · !", exact: true }).click();
  await a.getByText("Review conflicting changes").waitFor();
  assert.match(await a.locator(".conflict").innerText(), /device edit/);
  assert.match(await a.locator(".conflict").innerText(), /server edit/);
}
test("two devices preserve conflicts, retries, offline edits and composition", async () => {
  const ca = await browser.newContext({
      viewport: { width: 320, height: 800 },
    }),
    cb = await browser.newContext();
  const a = await page(ca),
    b = await page(cb);
  a.setDefaultTimeout(5000);
  b.setDefaultTimeout(5000);
  assert.equal(await a.evaluate(() => innerWidth), 320);
  await newNote(a, "Local", "durable text");
  await a.reload();
  assert.equal(await a.getByLabel("Note body").innerText(), "durable text");
  await conflict(a, b, "Device choice");
  await a.getByRole("button", { name: "Keep this device version" }).click();
  await sync(a);
  await status(a, "Saved to server");
  assert.equal(await a.getByLabel("Note body").innerText(), "device edit");
  await conflict(a, b, "Server choice");
  await a.getByRole("button", { name: "Keep server version" }).click();
  assert.equal(await a.getByLabel("Note body").innerText(), "server edit");
  await conflict(a, b, "Copy choice");
  await a.getByRole("button", { name: "Save this version as a copy" }).click();
  assert.equal(await a.getByLabel("Note body").innerText(), "device edit");
  assert.equal(
    await a.getByRole("button", { name: "Copy choice", exact: true }).count(),
    1,
  );
  assert.equal(
    await a
      .getByRole("button", { name: "Copy choice · !", exact: true })
      .count(),
    1,
  );
  await newNote(a, "Retry", "once");
  let requests = [];
  await a.route("**/api/notes/*", async (route) => {
    if (route.request().method() !== "PUT") return route.continue();
    requests.push(route.request().postData());
    if (requests.length === 1) {
      await route.fetch();
      return route.abort("failed");
    }
    return route.continue();
  });
  await sync(a);
  await status(a, "Sync failed");
  await a.reload();
  await a.getByRole("button", { name: "Retry", exact: true }).click();
  await sync(a);
  await status(a, "Saved to server");
  assert.equal(requests.length, 2);
  assert.equal(requests[0], requests[1]);
  await a.unrouteAll();
  await ca.setOffline(true);
  await edit(a, "Retry", "offline edit");
  assert.equal(await a.evaluate(() => navigator.onLine), false);
  await a.getByText("Offline", { exact: false }).first().waitFor();
  await ca.setOffline(false);
  await sync(a);
  await status(a, "Saved to server");
  await stop();
  start();
  await ready();
  await b.getByRole("button", { name: "Load server notes" }).click();
  await b.getByRole("button", { name: "Retry", exact: true }).click();
  assert.equal(await b.getByLabel("Note body").innerText(), "offline edit");
  const body = a.getByLabel("Note body");
  await body.click();
  await body.press("ControlOrMeta+A");
  const cdp = await ca.newCDPSession(a);
  await cdp.send("Input.imeSetComposition", {
    text: "नम",
    selectionStart: 2,
    selectionEnd: 2,
  });
  await cdp.send("Input.insertText", { text: "नमस्ते" });
  await status(a, "Saved on device");
  assert.equal(await body.innerText(), "नमस्ते");
  await a.reload();
  await a.getByRole("button", { name: "Retry", exact: true }).click();
  assert.equal(await a.getByLabel("Note body").innerText(), "नमस्ते");
  assert.equal(
    await a.evaluate(() => document.documentElement.scrollWidth <= innerWidth),
    true,
  );
  await a.keyboard.press("Tab");
  assert.notEqual(
    await a.evaluate(() => document.activeElement?.tagName),
    "BODY",
  );
  await ca.close();
  await cb.close();
});

test("a second tab cannot write until it reloads after the writer closes", async () => {
  const context = await browser.newContext();
  const first = await page(context);
  await newNote(first, "Shared", "original");
  const second = await context.newPage();
  second.setDefaultTimeout(5000);
  await second.goto(origin);
  await second
    .getByText("This workspace is open in another tab", { exact: false })
    .waitFor();
  assert.equal(await second.getByLabel("Note body").count(), 0);
  await edit(first, "Shared", "latest from first tab");
  await first.close();
  await second.reload();
  await second.getByLabel("Note body").waitFor();
  assert.equal(
    await second.getByLabel("Note body").innerText(),
    "latest from first tab",
  );
  await edit(second, "Shared", "new writer");
  await second.reload();
  assert.equal(await second.getByLabel("Note body").innerText(), "new writer");
  await context.close();
});

test("unavailable Web Locks fails closed", async () => {
  const context = await browser.newContext();
  await context.addInitScript(() =>
    Object.defineProperty(navigator, "locks", { value: undefined }),
  );
  const p = await context.newPage();
  await p.goto(origin);
  await p
    .getByText("This browser cannot coordinate editor tabs", { exact: false })
    .waitFor();
  assert.equal(await p.getByLabel("Note body").count(), 0);
  await context.close();
});
