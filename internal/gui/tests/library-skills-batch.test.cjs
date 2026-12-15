// Run with Node's test runner and Playwright on the module path; see README.md.
// Andrew: each tick on Library › Skills wrote every skill into every agent,
// about ten seconds a tick, one row after another. Clicks on several rows
// made close together go in one POST /api/library/skills/agents-batch; a
// row clicked back to what magpie has before it is sent isn't sent; one
// row's click alone still goes to skills/agents; the answer, the rows of
// those skills alone (part "skills"), is merged into the page; while a
// write is on its way the page stays free, the row says it is saving, and
// a click on another row still works; a failed write takes the rows back.
// No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/me";
const agent = (id, name) => ({ id, name, icon: "", skills: `${HOME}/.${id}/skills`, mcp: `${HOME}/.${id}/mcp.json` });
const skill = (name, agents) => ({ name, description: name + " desc", kind: "local", agents });
const answer = (skills) => ({ part: "skills", skills, gone: [], sameNameSkills: [], problems: [], result: { changed: ["codex"], problems: [] } });
const makeLib = (skills) => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [agent("claude", "Claude Code"), agent("codex", "Codex")],
  instructions: { agents: [] }, servers: [], skills, foundServers: [], projects: [], foundSkills: [], problems: [],
});

function server(state, posts, opts = {}) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data, status = 200) => route.fulfill({ status, json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"en",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang: "en", theme: "light" } });
    if (url.pathname === "/api/library") return json(makeLib(state.skills));
    if (url.pathname === "/api/library/skills/agents" && req.method() === "POST") {
      const body = req.postDataJSON();
      posts.push({ what: "skills/agents", body });
      if (opts.hold) await opts.hold;
      if (opts.fail) return route.fulfill({ status: 500, body: "disk full" });
      state.skills = state.skills.map((s) => (s.name === body.name ? { ...s, agents: [...body.agents].sort() } : s));
      return json(answer(state.skills.filter((s) => s.name === body.name)));
    }
    if (url.pathname === "/api/library/skills/agents-batch" && req.method() === "POST") {
      const body = req.postDataJSON();
      posts.push({ what: "skills/agents-batch", body });
      if (opts.hold) await opts.hold;
      if (opts.fail) return route.fulfill({ status: 500, body: "disk full" });
      const byName = new Map(body.items.map((it) => [it.name, [...it.agents].sort()]));
      state.skills = state.skills.map((s) => (byName.has(s.name) ? { ...s, agents: byName.get(s.name) } : s));
      return json(answer(state.skills.filter((s) => byName.has(s.name))));
    }
    if (url.pathname.startsWith("/api/library/") && req.method() === "POST") {
      posts.push({ what: url.pathname, body: req.postDataJSON() });
      return route.fulfill({ status: 500, body: "not this route" });
    }
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

async function openSkills(browser, state, posts, opts = {}) {
  const ctx = await browser.newContext({ viewport: { width: 1100, height: 760 }, reducedMotion: "reduce" });
  await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "skills"); } catch {} });
  const page = await ctx.newPage();
  page.setDefaultNavigationTimeout(60000);
  page.setDefaultTimeout(10000);
  await page.route("**/*", server(state, posts, opts));
  await page.goto("http://magpie.test/");
  await page.locator('button[data-view="library"]').click();
  await page.locator("#view-library .lib-skill").first().waitFor();
  return { ctx, page };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": skill-agent clicks batch across rows, drop no-ops, and roll back on error", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());

    await t.test("rapid cross-row clicks coalesce into one batch request", async () => {
      const state = { skills: [skill("alpha", ["claude"]), skill("beta", ["claude"]), skill("gamma", ["claude"])] };
      const posts = [];
      const { ctx, page } = await openSkills(browser, state, posts);
      const chip = (name, ag) => page.locator("#view-library .lib-skill").filter({ has: page.locator(".name", { hasText: new RegExp("^" + name + "$") }) }).locator(`.lib-ag[data-agent="${ag}"]`);

      await chip("alpha", "codex").click({ force: true });
      await chip("beta", "codex").click({ force: true });
      await chip("gamma", "codex").click({ force: true });
      await chip("gamma", "codex").click({ force: true }); // toggled back to original -> no-op
      await page.waitForTimeout(350);

      assert.equal(posts.length, 1, `expected 1 batched request, got ${posts.length}`);
      assert.equal(posts[0].what, "skills/agents-batch");
      assert.deepEqual(posts[0].body.items, [
        { name: "alpha", agents: ["claude", "codex"] },
        { name: "beta", agents: ["claude", "codex"] },
      ]);
      assert.equal(await chip("alpha", "codex").getAttribute("aria-pressed"), "true");
      assert.equal(await chip("beta", "codex").getAttribute("aria-pressed"), "true");
      assert.equal(await chip("gamma", "codex").getAttribute("aria-pressed"), "false");
      await ctx.close();
    });

    await t.test("single-row click still uses skills/agents", async () => {
      const state = { skills: [skill("alpha", ["claude"]), skill("beta", ["claude"])] };
      const posts = [];
      const { ctx, page } = await openSkills(browser, state, posts);
      const chip = page.locator("#view-library .lib-skill").filter({ has: page.locator(".name", { hasText: /^alpha$/ }) }).locator('.lib-ag[data-agent="codex"]');
      await chip.click({ force: true });
      await page.waitForTimeout(350);
      assert.deepEqual(posts, [{ what: "skills/agents", body: { name: "alpha", agents: ["claude", "codex"] } }]);
      await ctx.close();
    });

    await t.test("a row being written says so and leaves the page free", async () => {
      const state = { skills: [skill("alpha", ["claude"]), skill("beta", ["claude"])] };
      const posts = [];
      let let_go;
      const hold = new Promise((r) => { let_go = r; });
      const { ctx, page } = await openSkills(browser, state, posts, { hold });
      const row = (name) => page.locator("#view-library .lib-skill").filter({ has: page.locator(".name", { hasText: new RegExp("^" + name + "$") }) });
      await row("alpha").locator('.lib-ag[data-agent="codex"]').click();
      await page.waitForFunction(() => document.querySelector("#view-library .lib-agents[aria-busy=true]"));
      await page.waitForTimeout(350);
      assert.equal(posts.length, 1, "alpha's click is on its way");
      assert.equal(await page.locator("#view-library").getAttribute("aria-busy"), null, "the page isn't held");
      assert.equal(await page.locator("#view-library button:disabled").count(), 0, "no button is held");
      assert.equal(await row("alpha").locator(".lib-agents").getAttribute("aria-busy"), "true");
      // another row is clicked while alpha's write is out: it waits for that one, then goes
      await row("beta").locator('.lib-ag[data-agent="codex"]').click();
      assert.equal(await row("beta").locator('.lib-ag[data-agent="codex"]').getAttribute("aria-pressed"), "true");
      let_go();
      await page.waitForFunction(() => !document.querySelector("#view-library .lib-agents[aria-busy=true]"));
      assert.deepEqual(posts.map((p) => p.body), [{ name: "alpha", agents: ["claude", "codex"] }, { name: "beta", agents: ["claude", "codex"] }]);
      assert.deepEqual(state.skills.map((s) => s.agents), [["claude", "codex"], ["claude", "codex"]]);
      await ctx.close();
    });

    await t.test("batch failure rolls back failed rows and shows error", async () => {
      const state = { skills: [skill("alpha", ["claude"]), skill("beta", ["claude"])] };
      const posts = [];
      const { ctx, page } = await openSkills(browser, state, posts, { fail: true });
      const chip = (name, ag) => page.locator("#view-library .lib-skill").filter({ has: page.locator(".name", { hasText: new RegExp("^" + name + "$") }) }).locator(`.lib-ag[data-agent="${ag}"]`);

      await chip("alpha", "codex").click({ force: true });
      await chip("beta", "codex").click({ force: true });
      await page.locator("#status.err").waitFor();
      await page.waitForTimeout(100);
      assert.equal(await chip("alpha", "codex").getAttribute("aria-pressed"), "false");
      assert.equal(await chip("beta", "codex").getAttribute("aria-pressed"), "false");
      await ctx.close();
    });
  });
}
