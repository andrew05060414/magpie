// Run with Node's test runner and Playwright on the module path; see README.md.
// Providers switched off, and on again, together from Select's bar: each
// button is live only while it would change one of the picked, one click
// posts providers/switch {ids, off} for those alone, and the bar fits a
// narrow window. Every language, Chromium and WebKit; the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const prov = (id, name, off) => ({
  id, name, off, icon: "generic", chat: "https://" + id + ".example.com/v1", responses: "", anthropic: "", catalog: "",
  models: [{ id: "m1", name: "m1", on: true }], agents: [], fallback: [], headers: {}, host: id + ".example.com",
  key: { set: true, masked: "sk-…" + id }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "",
});

function serve(lang, posts) {
  let list = [prov("a", "Relay A"), prov("b", "Relay B"), prov("c", "Relay C"), prov("d", "Relay D"), prov("e", "Relay E", true)];
  const payload = (extra) => ({ providers: list, presets: [], excluded: [], gateway: { running: true, window: true }, ...extra });
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data, status = 200) => route.fulfill({ status, json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json(payload());
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers/switch") {
      const body = route.request().postDataJSON();
      posts.push(body);
      list = list.map((p) => body.ids.includes(p.id) ? { ...p, off: body.off } : p);
      return json(payload());
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    test(`${engine} ${lang}: providers switched off and on together`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      for (const width of [420, 1100]) {
        const page = await (await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], posts = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.addInitScript(() => localStorage.setItem("magpie.offProvidersOpen", "1"));
        await page.route("**/*", serve(lang, posts));
        await page.goto("http://magpie.test/?view=providers");
        const row = (name) => page.locator("#view-providers .row.provider", { hasText: name });
        await row("Relay A").waitFor();
        const bar = page.locator("#pvSel"), off = bar.locator(".pv-off"), on = bar.locator(".pv-on");

        await page.locator("#pvSelect").click();
        await bar.waitFor();
        assert.deepEqual([await off.isDisabled(), await on.isDisabled()], [true, true], "nothing picked");
        await row("Relay E").click();
        assert.deepEqual([await off.isDisabled(), await on.isDisabled()], [true, false], "one off picked");
        await bar.locator(".pv-pickall").check();
        assert.deepEqual([await off.isDisabled(), await on.isDisabled()], [false, false], "all picked");
        for (const b of await bar.locator("button").all()) {
          const x = await b.boundingBox();
          assert(x.x >= 0 && x.x + x.width <= width, "a button past the window: " + JSON.stringify(x));
        }
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, "no sideways scroll");
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-provider-bulk-switch.png`) });
        }

        await off.click();
        await bar.waitFor({ state: "hidden" });
        assert.deepEqual(posts, [{ ids: ["a", "b", "c", "d"], off: true }], "the one off already isn't asked again");
        assert.equal(await page.locator("#offProviders .row.provider").count(), 5);

        await page.locator("#pvSelect").click();
        await row("Relay B").click();
        await row("Relay C").click();
        await on.click();
        await bar.waitFor({ state: "hidden" });
        assert.deepEqual(posts[1], { ids: ["b", "c"], off: false });
        assert.equal(await page.locator("#providers .row.provider").count(), 2);
        assert.deepEqual(errors, []);
        await page.context().close();
      }
    });
  }
}
