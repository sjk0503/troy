#!/usr/bin/env node
// Regenerates the pictures in docs/images from the real app.
//
//   go build -o build/troy ./cmd/troy
//   node Scripts/screenshots.cjs [path/to/troy] [output folder]
//
// It seeds the example project into a scratch database (never your own), lets a short MCP
// session read it so the Insights page has something to show, starts `troy ui` on a free
// port and takes each picture with a headless browser, in English and in Korean.
//
// Needs Playwright with a Chromium it can start (`npm install -g playwright`, then
// `npx playwright install chromium`), which is why this is a script for maintainers and not
// part of the tests.
"use strict";

const { spawn, spawnSync } = require("node:child_process");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");

let chromium;
try {
  ({ chromium } = require("playwright"));
} catch {
  console.error("Playwright is not installed. Install it first: npm install -g playwright && npx playwright install chromium");
  process.exit(1);
}

const root = path.resolve(__dirname, "..");
const binary = path.resolve(process.argv[2] || path.join(root, "build", process.platform === "win32" ? "troy.exe" : "troy"));
const out = path.resolve(process.argv[3] || path.join(root, "docs", "images"));

if (!fs.existsSync(binary)) {
  console.error(`${binary} does not exist. Build it first: go build -o build/troy ./cmd/troy`);
  process.exit(1);
}

// What is shown. `route` follows "#"; the example project is always project 1.
const shots = [
  { name: "now", route: "/p/1/now" },
  { name: "graph", route: "/p/1/graph" },
  { name: "graph-focus", route: "/p/1/graph?mode=focus&focus=6" },
  { name: "records", route: "/p/1/records?r=6" },
  { name: "insights", route: "/insights" },
  { name: "now-dark", route: "/p/1/now", dark: true },
];

const languages = [
  { code: "en", locale: "en-US", demo: [], suffix: "" },
  { code: "ko", locale: "ko-KR", demo: ["--korean"], suffix: "-ko" },
];

function troy(database, args, options = {}) {
  const result = spawnSync(binary, ["--db", database, ...args], { encoding: "utf8", ...options });
  if (result.status !== 0) {
    throw new Error(`troy ${args.join(" ")} failed: ${result.stderr || result.stdout}`);
  }
  return result.stdout;
}

// A short session of an agent that only reads: it leaves rows in the usage log and nothing in
// the project.
function readOnlySession(database, cwd) {
  const requests = [
    { jsonrpc: "2.0", id: 1, method: "initialize", params: { protocolVersion: "2025-06-18", capabilities: {}, clientInfo: { name: "claude-code", version: "1" } } },
    { jsonrpc: "2.0", method: "notifications/initialized" },
    { jsonrpc: "2.0", id: 2, method: "tools/list", params: {} },
    { jsonrpc: "2.0", id: 3, method: "tools/call", params: { name: "troy_context", arguments: { project: 1 } } },
    { jsonrpc: "2.0", id: 4, method: "tools/call", params: { name: "troy_search", arguments: { query: "sync", project: 1 } } },
    { jsonrpc: "2.0", id: 5, method: "tools/call", params: { name: "troy_read", arguments: { ids: [6, 10] } } },
  ];
  const input = requests.map((request) => JSON.stringify(request)).join("\n") + "\n";
  const result = spawnSync(binary, ["--db", database, "mcp"], { input, encoding: "utf8", cwd });
  if (result.status !== 0) {
    throw new Error(`troy mcp failed: ${result.stderr}`);
  }
}

function startApp(database, cwd) {
  return new Promise((resolve, reject) => {
    const child = spawn(binary, ["--db", database, "ui", "--no-open"], { cwd, stdio: ["ignore", "pipe", "pipe"] });
    let text = "";
    const timer = setTimeout(() => reject(new Error("troy ui did not start within 15 seconds: " + text)), 15000);
    child.stdout.on("data", (chunk) => {
      text += chunk;
      const found = text.match(/http:\/\/127\.0\.0\.1:\d+\/\?t=[0-9a-f]+/);
      if (found) {
        clearTimeout(timer);
        resolve({ child, address: found[0] });
      }
    });
    child.on("exit", (code) => {
      clearTimeout(timer);
      reject(new Error(`troy ui ended early (${code}): ${text}`));
    });
  });
}

async function main() {
  fs.mkdirSync(out, { recursive: true });
  const browser = await chromium.launch();
  const problems = [];
  try {
    for (const language of languages) {
      const work = fs.mkdtempSync(path.join(os.tmpdir(), "troy-shots-"));
      const database = path.join(work, "troy.db");
      troy(database, ["demo", ...language.demo]);
      readOnlySession(database, work);
      const { child, address } = await startApp(database, work);
      try {
        const base = address.replace(/\?t=.*$/, "");
        for (const shot of shots) {
          const context = await browser.newContext({
            viewport: { width: 1440, height: 900 },
            deviceScaleFactor: 2,
            locale: language.locale,
            colorScheme: shot.dark ? "dark" : "light",
            reducedMotion: "reduce",
          });
          const page = await context.newPage();
          page.on("pageerror", (error) => problems.push(`${shot.name}${language.suffix}: ${error}`));
          page.on("console", (message) => {
            if (message.type() === "error") problems.push(`${shot.name}${language.suffix}: ${message.text()}`);
          });
          await page.goto(address, { waitUntil: "networkidle" });
          await page.goto(`${base}#${shot.route}`, { waitUntil: "networkidle" });
          await page.waitForTimeout(700);
          const file = path.join(out, `${shot.name}${language.suffix}.png`);
          await page.screenshot({ path: file });
          console.log("wrote " + path.relative(root, file));
          await context.close();
        }
      } finally {
        child.kill();
        fs.rmSync(work, { recursive: true, force: true });
      }
    }
  } finally {
    await browser.close();
  }
  if (problems.length > 0) {
    console.error("The app reported problems while the pictures were taken:\n  " + problems.join("\n  "));
    process.exit(1);
  }
}

main().catch((error) => {
  console.error(error.message || error);
  process.exit(1);
});
