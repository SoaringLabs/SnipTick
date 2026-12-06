import assert from 'node:assert/strict';
import { execFile } from 'node:child_process';
import { access, cp, mkdtemp, readFile, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { basename, join } from 'node:path';
import { after, before, test } from 'node:test';
import { fileURLToPath } from 'node:url';
import { promisify } from 'node:util';
import { runInNewContext } from 'node:vm';

const site = 'https://sniptick.soaring-labs.com';
const release = 'https://github.com/SoaringLabs/SnipTick/releases/latest';
const languages = [
  ['zh-CN', 'zh-Hans', '简体中文', 'zh_CN'],
  ['zh-TW', 'zh-Hant', '繁體中文', 'zh_TW'],
  ['en', 'en', 'English', 'en_US'],
  ['ja', 'ja', '日本語', 'ja_JP'],
  ['ko', 'ko', '한국어', 'ko_KR'],
  ['de', 'de', 'Deutsch', 'de_DE'],
  ['es', 'es', 'Español', 'es_ES'],
  ['fr', 'fr', 'Français', 'fr_FR'],
  ['pt-BR', 'pt-BR', 'Português (Brasil)', 'pt_BR'],
  ['ru', 'ru', 'Русский', 'ru_RU'],
];
const routes = ['', 'guide/'].flatMap((suffix) => languages.map(([lang, hreflang, name, ogLocale]) => {
  const home = lang === 'en' ? '/' : `/${lang}/`;
  return { lang, hreflang, name, ogLocale, home, path: home + suffix, guide: home + 'guide/' };
}));

let scratch;
let output;
before(async () => {
  scratch = await mkdtemp(join(tmpdir(), 'sniptick-seo-'));
  await cp(fileURLToPath(new URL('./', import.meta.url)), scratch, {
    recursive: true,
    filter: (path) => !['dist', 'node_modules', '.vercel'].includes(basename(path)),
  });
  await promisify(execFile)(process.execPath, ['build.mjs'], { cwd: scratch });
  output = join(scratch, 'dist');
});
after(async () => {
  if (scratch) await rm(scratch, { recursive: true, force: true });
});

const htmlFor = (route) => readFile(join(output, route, 'index.html'), 'utf8');

test('every published page has a canonical URL and reciprocal alternatives for the same content', async () => {
  const titles = new Set();
  const descriptions = new Set();
  for (const route of routes) {
    const html = await htmlFor(route.path);
    const canonical = site + route.path;
    const title = html.match(/<title>([^<]+)<\/title>/)[1];
    const description = html.match(/<meta name="description" content="([^"]+)">/)[1];
    const isGuide = route.path === route.guide;
    const alternatives = routes.filter(({ path, guide }) => (path === guide) === isGuide);
    assert.ok(html.includes(`<html lang="${route.lang}">`), route.path);
    assert.deepEqual([...html.matchAll(/<link rel="canonical" href="([^"]+)">/g)].map(([, url]) => url), [canonical]);
    assert.deepEqual(
      Object.fromEntries([...html.matchAll(/<link rel="alternate" hreflang="([^"]+)" href="([^"]+)">/g)].map(([, language, url]) => [language, url])),
      {
        ...Object.fromEntries(alternatives.map(({ hreflang, path }) => [hreflang, site + path])),
        'x-default': site + (isGuide ? '/guide/' : '/'),
      },
    );
    const ogAlternates = [...html.matchAll(/<meta property="og:locale:alternate" content="([^"]+)">/g)].map(([, locale]) => locale);
    assert.deepEqual(ogAlternates.sort(), alternatives.filter(({ path }) => path !== route.path).map(({ ogLocale }) => ogLocale).sort());
    assert.ok(html.includes(`<meta property="og:url" content="${canonical}">`), route.path);
    assert.ok(html.includes(`<meta name="twitter:title" content="${title}">`), route.path);
    assert.ok(html.includes(`<meta name="twitter:description" content="${description}">`), route.path);
    const shareImage = route.lang === 'zh-CN' ? '/assets/share-zh-CN.jpg' : '/assets/share-en.jpg';
    assert.ok(html.includes(`<meta property="og:image" content="${site}${shareImage}">`), route.path);
    assert.ok(html.includes(`<meta name="twitter:image" content="${site}${shareImage}">`), route.path);
    await access(join(output, shareImage));
    assert.equal([...html.matchAll(/<h1[ >]/g)].length, 1, route.path);
    assert.doesNotMatch(html, /\[\[\w+\]\]|content="[^"]*noindex/i, route.path);
    titles.add(title);
    descriptions.add(description);
  }
  assert.equal(titles.size, routes.length);
  assert.equal(descriptions.size, routes.length);
});

test('sitemap lists all twenty canonical pages and robots.txt points to it', async () => {
  const sitemap = await readFile(join(output, 'sitemap.xml'), 'utf8');
  const robots = await readFile(join(output, 'robots.txt'), 'utf8');
  assert.deepEqual([...sitemap.matchAll(/<loc>([^<]+)<\/loc>/g)].map(([, url]) => url).sort(), routes.map(({ path }) => site + path).sort());
  assert.equal(robots, `User-agent: *\nAllow: /\nSitemap: ${site}/sitemap.xml\n`);
});

test('structured data describes the free app and connects each localized guide', async () => {
  for (const route of routes) {
    const html = await htmlFor(route.path);
    const data = JSON.parse(html.match(/<script type="application\/ld\+json">([^<]+)<\/script>/)[1]);
    assert.equal(data['@context'], 'https://schema.org');
    const page = data['@graph'].find((item) => item['@type'] === 'WebPage');
    assert.equal(page.url, site + route.path);
    assert.equal(page.inLanguage, route.hreflang);
    const appId = site + '/#app';
    if (route.path === route.guide) {
      assert.deepEqual(page.about, { '@id': appId });
      continue;
    }
    const website = data['@graph'].find((item) => item['@type'] === 'WebSite');
    const app = data['@graph'].find((item) => item['@type'] === 'SoftwareApplication');
    assert.equal(website.url, site + '/');
    assert.deepEqual(page.mainEntity, { '@id': appId });
    assert.equal(app['@id'], appId);
    assert.equal(app.offers.price, 0);
    assert.equal(app.offers.url, release);
    assert.deepEqual(app.softwareHelp, { '@id': site + route.guide + '#page' });
  }
});

test('language dropdown follows the reference order, marks the current language and preserves the page', async () => {
  for (const route of routes) {
    const html = await htmlFor(route.path);
    const menu = html.match(/<details class="nav-language"[^>]*>([\s\S]+?)<\/details>/)[1];
    const options = [...menu.matchAll(/<a lang="([^"]+)" hreflang="([^"]+)" href="([^"]+)"( aria-current="page")?>([^<]+)/g)];
    const isGuide = route.path === route.guide;
    const expected = routes.filter(({ path, guide }) => (path === guide) === isGuide);
    assert.deepEqual(options.map(([, lang, hreflang, path, current, name]) => (
      { lang, hreflang, path, current: Boolean(current), name }
    )), expected.map(({ lang, hreflang, path, name }) => ({ lang, hreflang, path, current: path === route.path, name })));
    assert.equal(menu.match(/class="language-check"/g).length, 1);
    assert.ok(html.includes('class="nav-link nav-github" href="https://github.com/SoaringLabs/SnipTick"'));
    assert.ok(html.includes('id="github-stars" class="github-stars" hidden'));
    assert.ok(html.includes('<script src="/header.js" defer></script>'));
  }
});

test('the guide and its navigation work from static HTML, with the demo confined to home pages', async () => {
  for (const route of routes.filter(({ path, guide }) => path !== guide)) {
    const home = await htmlFor(route.path);
    const guide = await htmlFor(route.guide);
    assert.ok(home.includes(`href="${route.guide}"`), route.path);
    assert.ok(home.includes('<script src="/demo.js" defer></script>'), route.path);
    assert.ok(guide.includes(`href="${route.path}#workbench"`), route.guide);
    assert.ok(guide.includes(`href="${release}"`), route.guide);
    assert.doesNotMatch(guide, /\/demo\.js|id="demo-copy"/);
    for (const id of ['install', 'capture', 'save', 'ocr']) {
      assert.ok(guide.includes(`href="#${id}"`) && guide.includes(`id="${id}"`), route.guide);
    }
    const images = [...guide.matchAll(/<img src="(\/assets\/guide-[^"]+)".+?loading="lazy".+?alt="[^"]+"/g)];
    assert.equal(images.length, 2);
    await Promise.all(images.map(([, src]) => access(join(output, src))));
  }
});

test('all localizations include demo feedback and accessible demo control names', async () => {
  const english = await htmlFor('/');
  const englishDemo = JSON.parse(english.match(/id="demo-copy" type="application\/json">([^<]+)<\/script>/)[1]);
  for (const { lang, home, path } of routes.filter(({ path, home }) => path === home)) {
    const html = await htmlFor(path);
    const demo = JSON.parse(html.match(/id="demo-copy" type="application\/json">([^<]+)<\/script>/)[1]);
    assert.deepEqual(Object.keys(demo).sort(), Object.keys(englishDemo).sort(), lang);
    for (const [key, value] of Object.entries(demo)) assert.ok(value.trim(), `${lang}: ${key}`);
    if (lang === 'en') continue;
    assert.notEqual(demo.captureHint, englishDemo.captureHint, lang);
    assert.notEqual(demo.ocrHint, englishDemo.ocrHint, lang);
    assert.doesNotMatch(html, /aria-label="(?:Reset|Confirm|Stroke style|Pin preview)"/, lang);
  }
});

test('header shows the real star count and keeps the fallback for missing or invalid data', async () => {
  const script = await readFile(join(output, 'header.js'), 'utf8');
  const badge = { hidden: true };
  const count = { textContent: '' };
  const menuHandlers = new Map();
  const documentHandlers = new Map();
  const trigger = { focus() { this.focused = true; } };
  const menu = {
    open: false,
    querySelector: () => trigger,
    contains: (target) => target === trigger,
    addEventListener: (name, handler) => menuHandlers.set(name, handler),
  };
  const elements = { 'nav-language': menu, 'github-stars': badge, 'github-star-count': count };
  const document = {
    documentElement: { lang: 'de' },
    getElementById: (id) => elements[id],
    addEventListener: (name, handler) => documentHandlers.set(name, handler),
  };
  const run = (fetch) => runInNewContext(script, { document, fetch, AbortSignal });

  await run(async () => { throw new Error('network unavailable'); });
  assert.equal(badge.hidden, true);
  await run(async () => ({ ok: true, json: async () => ({ stargazers_count: -1 }) }));
  assert.equal(badge.hidden, true);
  await run(async (url) => {
    assert.equal(url, 'https://api.github.com/repos/SoaringLabs/SnipTick');
    return { ok: true, json: async () => ({ stargazers_count: 12345 }) };
  });
  assert.equal(badge.hidden, false);
  assert.equal(count.textContent, new Intl.NumberFormat('de').format(12345));

  menu.open = true;
  menuHandlers.get('keydown')({ key: 'Escape' });
  assert.equal(menu.open, false);
  assert.equal(trigger.focused, true);
  menu.open = true;
  documentHandlers.get('click')({ target: trigger });
  assert.equal(menu.open, true);
  documentHandlers.get('click')({ target: {} });
  assert.equal(menu.open, false);
});
