// Run with Node's test runner and Playwright on the module path; see README.md.
// A Remote magpie's quotas among the Usage page's cards: each provider a
// card of its own, named with the computer ("Codex · Office"), side by
// side with this computer's and dragged on its own (bundled on one card
// for the computer they stood in a single narrow column). An order saved
// when they were one card, by the computer's id, still holds. In the tray
// panel's Allowances tab they come after this computer's, under the
// computer's name. No backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { recordNavigationErrors } = require("./reader.cjs");

const assets = process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets");
const H = 3600e3;
const iso = (ms) => new Date(ms).toISOString();

function fixtures(now, panel) {
  const at = iso(now - 5 * 60e3);
  // in the panel, a balance of this computer's last and the remote's first:
  // one run of balances, were they not kept apart
  if (panel) return [
    { provider: "codex", name: "Codex", icon: "openai", plan: "Plus", user: "b@x.com", readAt: at, windows: [{ name: "5 hours", used: 50, resetsAt: iso(now + 2 * H) }] },
    { provider: "office/kimi", name: "Kimi · Office", icon: "kimi-color", balance: "¥12.00", from: "Office", kind: "balance", readAt: at, windows: [] },
    { provider: "office/codex", name: "Codex · Office", icon: "openai", plan: "Pro", user: "a@x.com", from: "Office", kind: "subscription", readAt: at, windows: [{ name: "5 hours", used: 30, resetsAt: iso(now + 2 * H) }] },
    { provider: "office/claude", name: "Claude Code · Office", icon: "claude-color", plan: "Max", user: "c@x.com", from: "Office", kind: "subscription", readAt: at, windows: [{ name: "5 hours", used: 12, resetsAt: iso(now + 3 * H) }, { name: "Week", used: 40 }] },
    { provider: "claude", name: "Claude Code", icon: "claude-color", plan: "Pro", user: "d@x.com", readAt: at, windows: [{ name: "5 hours", used: 70, resetsAt: iso(now + H) }] },
    { provider: "deepseek", name: "DeepSeek", icon: "deepseek-color", balance: "$4.00", readAt: at, windows: [] },
  ];
  return [
    { provider: "codex", name: "Codex", icon: "openai", plan: "Plus", user: "b@x.com", readAt: at, windows: [{ name: "5 hours", used: 50, resetsAt: iso(now + 2 * H) }] },
    { provider: "office/codex", name: "Codex · Office", icon: "openai", plan: "Pro", user: "a@x.com", from: "Office", kind: "subscription", readAt: at, windows: [{ name: "5 hours", used: 30, resetsAt: iso(now + 2 * H) }] },
    { provider: "deepseek", name: "DeepSeek", icon: "deepseek-color", balance: "$4.00", readAt: at, windows: [] },
    { provider: "office/claude", name: "Claude Code · Office", icon: "claude-color", plan: "Max", user: "c@x.com", from: "Office", kind: "subscription", readAt: at, windows: [{ name: "5 hours", used: 12, resetsAt: iso(now + 3 * H) }, { name: "Week", used: 40 }] },
    { provider: "office/kimi", name: "Kimi · Office", icon: "kimi-color", balance: "¥12.00", from: "Office", kind: "balance", readAt: at, windows: [] },
    { provider: "claude", name: "Claude Code", icon: "claude-color", plan: "Pro", user: "d@x.com", readAt: at, windows: [{ name: "5 hours", used: 70, resetsAt: iso(now + H) }] },
    { provider: "attic", name: "Attic", icon: "magpie", from: "Attic", kind: "subscription", windows: [],
      error: "remote magpie doesn't share its quotas; update magpie on that computer" },
    // one provider's cards: its own card, named for both already
    { provider: "home/zai", name: "GLM · Home", icon: "zai", plan: "Lite", user: "e@x.com", from: "Home", kind: "subscription", readAt: at, windows: [{ name: "5 hours", used: 5, resetsAt: iso(now + H) }] },
  ];
}

function serve(lang, order, panel, remoteOnly = false, control = {}) {
  const settings = { theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd", usageOrder: order };
  const quotas = fixtures(Date.now(), panel).filter((q) => !remoteOnly || q.from === "Office");
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (body) => route.fulfill({ json: body });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme: "light", web: true })};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/creditscap.js" && control.credits) await control.credits;
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/usage/arrange") {
      const next = route.request().postDataJSON().order;
      if (control.fail) return route.fulfill({ status: 500, json: { error: "Couldn't save order" } });
      if (control.hold) await control.hold;
      settings.usageOrder = next;
      control.saved?.push(next);
      return json(settings);
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/usage/quotas") {
      control.reads = (control.reads || 0) + 1;
      return route.fulfill({ json: quotas, headers: control.poll ? { "X-Magpie-Reading": "1" } : {} });
    }
    if (url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/usage") return json({ calls: 0, cost: 0, days: [], agents: [], models: [], keys: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

async function open(browser, lang, width, url, order = [], control = {}) {
  const errors = [];
  const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" })).newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  recordNavigationErrors(page, browser.browserType().name(), errors);
  await page.route("**/*", serve(lang, order, url.includes("mode=panel"), url.includes("remote-only"), control));
  await page.goto(url);
  return { page, errors };
}

const usageCards = (page) => page.evaluate(() => [...document.querySelectorAll("#subscriptionUsage > .subscription-card")].map((c) => ({
  provider: c.dataset.key,
  head: c.querySelector(":scope > .subscription-head b").textContent,
  handle: !!c.querySelector(":scope > .subscription-head .us-handle"),
  r: c.getBoundingClientRect().toJSON(),
})));
const packed = (page) => page.waitForFunction(() => document.querySelector("#subscriptionUsage").classList.contains("packed") && !document.querySelector("#subscriptionUsage .skeleton"));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a card that gains credit controls fits on their first frame`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    let release;
    const credits = new Promise((r) => { release = r; });
    t.after(release);
    const { page, errors } = await open(browser, "en", 1600, "http://magpie.test/?view=usage", [], { credits });
    const card = page.locator('#subscriptionUsage.packed > [data-provider="codex"]');
    await card.locator(".quota-credits").waitFor();
    // Leave the first packing behind. Waiting for the buttons before
    // measuring misses the one frame before the resize observer packs
    // again, when the second card covered part of the first one (#11391).
    await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(() => r()))));
    assert.equal(await card.locator(".ar-credits-first").count(), 0);
    await page.evaluate(() => {
      const measure = () => {
        const row = document.querySelector('#subscriptionUsage [data-provider="codex"] .ar-credits-first');
        if (!row) return requestAnimationFrame(measure);
        const c = row.closest(".subscription-card"), r = c.getBoundingClientRect();
        const below = [...c.parentElement.children].filter((e) => e !== c)
          .map((e) => e.getBoundingClientRect()).filter((b) => b.left < r.right && b.right > r.left && b.top >= r.top);
        window.firstCreditFrame = { gap: Math.min(...below.map((b) => b.top - r.bottom)) };
      };
      requestAnimationFrame(measure);
    });
    release();
    const { gap } = await (await page.waitForFunction(() => window.firstCreditFrame)).jsonValue();
    assert.ok(gap >= 6, `a card below Codex on the first frame had a gap of ${gap}px`);
    assert.deepEqual(errors, []);
  });

  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    test(`${engine} ${lang}: a Remote magpie's providers are cards of their own`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      for (const width of [1600, 1000, 420]) {
        const { page, errors } = await open(browser, lang, width, "http://magpie.test/?view=usage&remote-only");
        await packed(page);
        const cards = await usageCards(page);
        assert.deepEqual(cards.map((c) => c.provider), ["office/codex", "office/claude", "office/kimi"], `${width}px`);
        assert.ok(cards.every((c) => c.handle && c.head.endsWith(" · Office")), JSON.stringify(cards));
        const cols = new Set(cards.map((c) => Math.round(c.r.left))).size;
        if (width >= 1000) assert.equal(cols, 3, `${width}px: ${cols} columns`);
        else assert.equal(cols, 1, `${width}px: ${cols} columns`);
        assert.ok(!(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth)), `page overflows at ${width}px`);
        assert.deepEqual(errors, []);
        await page.context().close();
      }
      // one card moved by its own handle, saved through a reload, the
      // others left where they were
      const control = { saved: [] };
      const { page, errors } = await open(browser, lang, 1600, "http://magpie.test/?view=usage", ["office"], control);
      await packed(page);
      const keys = async () => (await usageCards(page)).map((c) => c.provider);
      const before = await keys();
      // the order saved for the computer's one card: its cards, first
      assert.deepEqual(before.slice(0, 3), ["office/codex", "office/claude", "office/kimi"]);
      const saved = page.waitForResponse((r) => new URL(r.url()).pathname === "/api/usage/arrange");
      await page.locator('[data-key="office/kimi"] .us-handle').focus();
      await page.keyboard.press("Alt+ArrowLeft");
      await saved;
      await page.reload();
      await packed(page);
      const want = [...before];
      want.splice(1, 0, ...want.splice(2, 1));
      assert.deepEqual(await keys(), want);
      // the tray's Usage tab: still under the computer's name
      const { page: panel, errors: panelErrors } = await open(browser, lang, 440, "http://magpie.test/?mode=panel", control.saved.at(-1));
      await panel.locator('#ptabs [data-ptab="usage"]').click();
      const names = panel.locator('#panelQuota .pq-remote[data-from="office"] > .pq-group > .pq-gh .pq-gn');
      await names.first().waitFor();
      assert.deepEqual((await names.allTextContents()).filter((name) => name.startsWith("C")), ["Codex", "Claude Code"]);
      assert.deepEqual(errors, []);
      assert.deepEqual(panelErrors, []);
    });
  }
}
