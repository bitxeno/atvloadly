import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import { createServer } from "vite";
import { createSSRApp } from "vue";
import { renderToString } from "vue/server-renderer";

test("the selected UI language survives a change to the generic i18next cache", async (t) => {
  const values = new Map();
  globalThis.window = {
    location: new URL("http://localhost/#/home"),
    localStorage: {
      getItem: (key) => values.get(key) ?? null,
      setItem: (key, value) => values.set(key, value),
      removeItem: (key) => values.delete(key),
    },
  };
  t.after(() => { delete globalThis.window; });

  const vite = await createServer({ server: { middlewareMode: true, hmr: false } });
  t.after(() => vite.close());
  const { default: i18n, i18nReady, languages } = await vite.ssrLoadModule("/src/i18n.js");
  await i18nReady;

  for (const lang of ["zh-CN", "sv"]) {
    await i18n.changeLanguage(lang);
    window.localStorage.setItem("i18nextLng", "zh");
    // Run the same detection that i18next uses on a fresh page load.
    await i18n.changeLanguage();
    assert.equal(i18n.resolvedLanguage, lang);
  }

  window.location.search = "?lng=zh";
  await i18n.changeLanguage();
  assert.equal(i18n.resolvedLanguage, "zh-CN");

  for (const lang of Object.keys(languages)) {
    await i18n.changeLanguage(lang);
    assert.equal(i18n.resolvedLanguage, lang);
  }
  for (const [lang, resolved] of [["de-AT", "de"], ["sr-Latn-RS", "sr-Latn"], ["ja", "en"]]) {
    await i18n.changeLanguage(lang);
    assert.equal(i18n.resolvedLanguage, resolved);
  }
});

test("the language menu marks the selected language", async (t) => {
  globalThis.window = {
    location: new URL("http://localhost/#/home"),
    localStorage: { getItem: () => null, setItem: () => {} },
    matchMedia: () => ({ matches: false }),
  };
  t.after(() => { delete globalThis.window; });

  const vite = await createServer({ server: { middlewareMode: true, hmr: false } });
  t.after(() => vite.close());
  const { default: api } = await vite.ssrLoadModule("/src/api/api.js");
  api.syncLang = api.getVersion = () => Promise.resolve({});
  const { default: layout } = await vite.ssrLoadModule("/src/page/layout.vue");

  const app = createSSRApp(layout);
  Object.assign(app.config.globalProperties, {
    $t: (key) => key,
    $i18next: { language: "de" },
    $route: { path: "/home" },
  });
  app.config.warnHandler = () => {};
  const html = await renderToString(app);
  assert.match(html, /<button class="active"[^>]*>Deutsch</);
});

test("the app is shown once its language is loaded, or if that fails", async () => {
  const main = readFileSync(new URL("../src/main.js", import.meta.url), "utf8");
  const start = main.slice(main.indexOf("i18nReady."));
  const run = new Function("i18nReady", "app", `return ${start}`);
  for (const result of [Promise.resolve(), Promise.reject(new Error("offline"))]) {
    const mounted = [];
    const shown = run(result, { mount: (id) => mounted.push(id) });
    assert.deepEqual(mounted, []);
    await shown.catch(() => {});
    assert.deepEqual(mounted, ["#app"]);
  }
});
