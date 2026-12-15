const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/me";
const agent = (id, name, icon) => ({ id, name, icon, skills: `${HOME}/.${id}/skills`, mcp: `${HOME}/.${id}/mcp.json` });

function server(state, posts) {
  return async (route) => {
    const req = route.request();
    const url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"zh",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang: "zh", theme: "light" } });
    if (url.pathname === "/api/library") return json(state.lib);
    if (url.pathname === "/api/library/skills/ungroup") {
      const b = req.postDataJSON();
      posts.push({ path: url.pathname, body: b });
      state.lib.skillGroups = state.lib.skillGroups.filter((g) => g.name !== b.name);
      return json({ ...state.lib, result: { changed: [] } });
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

test("nested user skill groups (Parent / Child) render under one parent card with subheadings", async (t) => {
  const browser = await chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" });
  t.after(() => browser.close());

  const state = {
    lib: {
      dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
      agents: [agent("claude", "Claude Code", "claudecode-color")],
      instructions: { agents: [], sets: [] }, servers: [], foundServers: [], projects: [], foundSkills: [], problems: [],
      skills: [
        { name: "frontend-design", kind: "github", icon: "/api/icon?name=anthropic", source: "https://github.com/anthropics/skills/tree/HEAD/skills/frontend-design", description: "d", agents: ["claude"] },
        { name: "modern-web-guidance", kind: "github", icon: "/api/icon?name=google", source: "https://github.com/GoogleChrome/modern-web-guidance/tree/HEAD/skills/modern-web-guidance", description: "d", agents: ["claude"] },
        { name: "impeccable", kind: "folder", source: `${HOME}/skills/impeccable`, description: "d", agents: ["claude"] },
        { name: "other-skill", kind: "folder", source: `${HOME}/skills/other-skill`, description: "d", agents: ["claude"] },
      ],
      skillGroups: [
        { name: "前端 / Anthropic", skills: ["frontend-design"] },
        { name: "前端 / Google", skills: ["modern-web-guidance", "impeccable"] },
      ],
    },
  };
  const posts = [];
  const ctx = await browser.newContext({ viewport: { width: 1100, height: 760 }, reducedMotion: "reduce" });
  await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "skills"); localStorage.setItem("magpie.skillPart", "library"); } catch {} });
  const page = await ctx.newPage();
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", server(state, posts));
  await page.goto("http://magpie.test/");
  await page.locator('button[data-view="library"]').click();

  const v = page.locator("#view-library");
  await v.locator('.lib-group[data-group="my:前端"]').waitFor();
  assert.equal(await v.locator(".lib-group").count(), 2);
  assert.equal(await v.locator('.lib-group[data-group="my:前端"] .lib-grouphead .name').textContent(), "前端");
  const subs = await v.locator(".lib-subhead").evaluateAll((hs) => hs.map((h) => [h.querySelector(".name").textContent, h.querySelector(".sub").textContent]));
  assert.deepEqual(subs, [["Anthropic", "1"], ["Google", "2"]]);

  // a part shows its skills' avatar only when every skill in it has that
  // one: Google's mixes an icon with a folder skill, so it gets the plain mark
  const firstSub = v.locator(".lib-subhead").first();
  assert.equal(await firstSub.locator(".lib-logo").count(), 1);
  const mixed = v.locator(".lib-subhead").nth(1);
  assert.equal(await mixed.locator(".lib-logo").count(), 0);
  assert.equal(await mixed.locator(".lib-glyph").count(), 1);

  // Subheading has Rename & Ungroup buttons; clicking Ungroup removes that subgroup only
  assert.equal(await firstSub.locator(".lib-grouprename").count(), 1);
  await firstSub.locator(".lib-ungroup").click();
  await page.waitForFunction(() => document.querySelectorAll("#view-library .lib-subhead").length === 1);
  assert.deepEqual(posts.map((p) => p.body.name), ["前端 / Anthropic"]);
  assert.deepEqual(errors, []);
  await ctx.close();
});
