import assert from 'node:assert/strict';
import { execFile } from 'node:child_process';
import { createHash } from 'node:crypto';
import { access, cp, mkdtemp, readFile, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { basename, join } from 'node:path';
import { after, before, test } from 'node:test';
import { fileURLToPath } from 'node:url';
import { promisify } from 'node:util';
import { runInNewContext } from 'node:vm';

const site = 'https://sniptick.soaring-labs.com';
const release = 'https://github.com/SoaringLabs/SnipTick/releases/latest';
const homebrewCommand = 'brew install --cask soaringlabs/tap/sniptick';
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

const runBuild = (cwd, env = {}) => promisify(execFile)(process.execPath, ['build.mjs'], {
  cwd,
  env: { ...process.env, SNIPTICK_RELEASE_VERSION: '', POSTHOG_PROJECT_TOKEN: '', POSTHOG_HOST: '', VERCEL_ENV: '', ...env },
});

async function copyWebsite() {
  const directory = await mkdtemp(join(tmpdir(), 'sniptick-site-'));
  await cp(fileURLToPath(new URL('./', import.meta.url)), directory, {
    recursive: true,
    filter: (path) => !['dist', 'node_modules', '.vercel'].includes(basename(path)),
  });
  return directory;
}

let scratch;
let output;
before(async () => {
  scratch = await copyWebsite();
  await runBuild(scratch);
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
    const stylesheet = html.match(/<link rel="stylesheet" href="(\/styles\.([a-f0-9]{12})\.css)">/);
    assert.ok(stylesheet, route.path);
    assert.equal(createHash('sha256').update(await readFile(join(output, stylesheet[1]))).digest('hex').slice(0, 12), stylesheet[2]);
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
    assert.ok(html.includes('<meta name="robots" content="index, follow, max-image-preview:large, max-snippet:-1, max-video-preview:-1">'));
    assert.ok(html.includes('<meta name="application-name" content="SnipTick">'));
    assert.ok(html.includes('<link rel="sitemap" type="application/xml" href="/sitemap.xml">'));
    assert.ok(html.includes('<meta property="og:updated_time" content="2027-01-01T00:00:00Z">'));
    titles.add(title);
    descriptions.add(description);
  }
  assert.equal(titles.size, routes.length);
  assert.equal(descriptions.size, routes.length);
});

const policies = ['/privacy/', '/zh-CN/privacy/'];

test('every footer leads to a static privacy policy with matching language links', async () => {
  for (const { path, lang } of routes) {
    const target = lang === 'zh-CN' ? policies[1] : policies[0];
    assert.ok((await htmlFor(path)).includes(`href="${target}">`), path);
  }
  for (const path of policies) {
    const html = await htmlFor(path);
    assert.ok(html.includes(`<link rel="canonical" href="${site}${path}">`));
    assert.ok(html.includes(`href="${path}" aria-current="page">`));
    assert.match(html, /href="mailto:support@soaring-labs.com"/);
    assert.match(html, /PostHog/);
    assert.match(html, /AI Redaction|AI 打码/);
    assert.match(html, /Send Text Only|仅发送文字/);
    assert.doesNotMatch(html, /analytics\.js|demo-copy|\[\[\w+\]\]/);
    assert.deepEqual([...html.matchAll(/<link rel="alternate" hreflang="([^"]+)" href="([^"]+)">/g)]
      .map(([, lang, url]) => [lang, url]), [['en', site + policies[0]], ['zh-Hans', site + policies[1]], ['x-default', site + policies[0]]]);
  }
});

test('sitemap lists all canonical pages and robots.txt points to it', async () => {
  const sitemap = await readFile(join(output, 'sitemap.xml'), 'utf8');
  const robots = await readFile(join(output, 'robots.txt'), 'utf8');
  assert.deepEqual([...sitemap.matchAll(/<loc>([^<]+)<\/loc>/g)].map(([, url]) => url).sort(), [...routes.map(({ path }) => site + path), ...policies.map((path) => site + path)].sort());
  assert.equal([...sitemap.matchAll(/<lastmod>([^<]+)<\/lastmod>/g)].length, routes.length + policies.length);
  assert.ok(sitemap.includes('<lastmod>2027-01-01</lastmod>'));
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
    assert.equal(page.dateModified, '2027-01-01T00:00:00Z');
    assert.deepEqual(page.publisher, { '@id': site + '/#publisher' });
    const description = page.description.replaceAll('&', '&amp;').replaceAll('"', '&quot;');
    for (const tag of ['name="description"', 'property="og:description"', 'name="twitter:description"']) {
      assert.ok(html.includes(`<meta ${tag} content="${description}">`), route.path);
    }
    const appId = site + '/#app';
    if (route.path === route.guide) {
      assert.deepEqual(page.about, { '@id': appId });
      continue;
    }
    const website = data['@graph'].find((item) => item['@type'] === 'WebSite');
    const app = data['@graph'].find((item) => item['@type'] === 'SoftwareApplication');
    const publisher = data['@graph'].find((item) => item['@type'] === 'Organization');
    const publisherId = site + '/#publisher';
    assert.equal(website.url, site + '/');
    assert.deepEqual(publisher, {
      '@type': 'Organization', '@id': publisherId, name: 'Soaring Labs', url: 'https://github.com/SoaringLabs',
      logo: site + '/assets/sniptick.png',
      brand: { '@type': 'Brand', name: 'SnipTick', url: site + '/' },
      sameAs: [release.replace('/releases/latest', '')],
    });
    assert.deepEqual(website.publisher, { '@id': publisherId });
    assert.deepEqual(page.mainEntity, { '@id': appId });
    assert.equal(app['@id'], appId);
    assert.deepEqual(app.publisher, { '@id': publisherId });
    assert.equal(app.operatingSystem, 'macOS 13.0 or later');
    assert.equal(app.processorRequirements, 'Apple silicon or Intel');
    assert.equal(app.offers.price, 0);
    assert.equal(app.offers.url, release);
    assert.equal(app.downloadUrl, release);
    assert.equal(app.description, page.description);
    assert.equal(new Set(app.featureList).size, 7);
    assert.ok(app.featureList.every(feature => typeof feature === 'string' && feature.trim()));
    assert.ok(app.featureList.includes(html.match(/<h2 id="pin-title">([^<]+)<\/h2>/)[1]));
    assert.equal(app.softwareVersion, '0.6.0');
    assert.ok(html.includes('v' + app.softwareVersion));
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
    const header = html.match(/<script src="(\/header\.([a-f0-9]{12})\.js)" defer><\/script>/);
    assert.ok(header, route.path);
    const bytes = await readFile(join(output, header[1]));
    assert.equal(createHash('sha256').update(bytes).digest('hex').slice(0, 12), header[2]);
    assert.deepEqual(bytes, await readFile(join(output, 'header.js')));
  }
});

test('the guide and its navigation work from static HTML, with the demo confined to home pages', async () => {
  for (const route of routes.filter(({ path, guide }) => path !== guide)) {
    const home = await htmlFor(route.path);
    const guide = await htmlFor(route.guide);
    assert.ok(home.includes(`href="${route.guide}"`), route.path);
    const hero = home.match(/<div class="hero-main">([\s\S]+?)<\/div>\s*<aside class="hero-rail">/)[1];
    assert.doesNotMatch(hero, /#redact/, route.path);
    assert.deepEqual([...home.matchAll(/data-step="(\w+)"/g)].map(m => m[1]), ['markup', 'redact', 'ocr', 'translate']);
    for (const id of ['capture', 'scroll', 'redact', 'translate', 'ocr', 'pins', 'save', 'recents']) {
      assert.ok(home.includes(`href="${route.guide}#${id}"`), route.path + id);
    }
    assert.match(home, /class="nav-cell nav-meta mono">macOS 13\.0/, route.path);
    assert.match(guide, /macOS 13\.0/, route.guide);
    const demo = home.match(/<script src="(\/demo\.([a-f0-9]{12})\.js)" defer><\/script>/);
    assert.ok(demo, route.path);
    assert.equal(createHash('sha256').update(await readFile(join(output, demo[1]))).digest('hex').slice(0, 12), demo[2]);
    assert.ok(guide.includes(`href="${route.path}#workbench"`), route.guide);
    assert.ok(guide.includes(`href="${release}"`), route.guide);
    assert.doesNotMatch(guide, /\/demo(?:\.[a-f0-9]{12})?\.js|\/homebrew\.js|id="demo-copy"|id="brew-command"/);
    for (const id of ['install', 'capture', 'scroll', 'redact', 'pins', 'save', 'translate', 'ocr', 'recents', 'shortcut']) {
      assert.ok(guide.includes(`href="#${id}"`) && guide.includes(`id="${id}"`), route.guide);
    }
    assert.ok(home.includes(`href="${route.guide}#scroll"`));
    const save = guide.split('id="save"')[1].split('</section>')[0];
    assert.match(save, /PNG[^<]*<\/p>\s*<p>[^<]*PNG[^<]*JPEG[^<]*TIFF[^<]*WebP/);
    assert.match(home, /id="recent-search"[^>]+aria-label="[^"]+"/);
    assert.match(home, /id="cap-scroll"[^>]+aria-label="[^"]+"/);
    const images = [...guide.matchAll(/<img src="(\/assets\/guide-[^"]+)".+?loading="lazy".+?alt="[^"]+"/g)];
    assert.equal(images.length, ['en', 'zh-CN'].includes(route.lang) ? 4 : 3, route.guide);
    await Promise.all(images.map(([, src]) => access(join(output, src))));
  }
});

test('localized pin tutorials and contextual links are available without running the demo', async () => {
  const headings = new Set();
  for (const { lang, home, guide } of routes.filter(route => route.path === route.home)) {
    const landing = await htmlFor(home);
    const section = (await htmlFor(guide)).split('id="pins"')[1].split('</section>')[0];
    headings.add(section.match(/<h2 id="pins-title">([^<]+)<\/h2>/)[1]);
    assert.equal(section.match(/<li>/g).length, 3);
    const expectedImg = lang === 'zh-CN' ? '/assets/guide-pins-zh-CN.png' : '/assets/guide-pins.png';
    const imgMatch = section.match(/<img src="([^"]+)"[^>]+alt="([^"]+)">\s*<figcaption>([^<]+)<\/figcaption>/);
    assert.ok(imgMatch, lang);
    assert.equal(imgMatch[1], expectedImg, lang);
    assert.notEqual(imgMatch[2], imgMatch[3], `${lang}: pins alt and figcaption must differ`);
    const labels = ['capture', 'pins', 'save'].map(id => landing.split(`href="${guide}#${id}">`)[1].split('</a>')[0]);
    assert.equal(new Set(labels).size, 3);
    if (home === '/zh-CN/') assert.match(landing, /name="description" content="[^"]*贴图置顶/);
    if (home === '/') assert.match(landing, /name="description" content="[^"]*pin screenshots/i);
  }
  assert.equal(headings.size, languages.length);
});

test('capture, edit and pins are separate sections with localized static content', async () => {
  for (const { home, guide } of routes.filter(({ path, home }) => path === home)) {
    const html = await htmlFor(home);
    const instructions = await htmlFor(guide);
    for (const id of ['workbench', 'tools', 'pins']) {
      const section = html.split(`id="${id}"`)[1].split('</section>')[0];
      assert.match(section, /<h2[^>]*>[^<]+<\/h2>/);
    }
    assert.doesNotMatch(html, /spec-grid|\[\[\w+\]\]/);
    assert.ok(instructions.includes(`href="${home}#pins"`));
    for (const [, id] of html.matchAll(/href="[^"]*\/guide\/#([a-z]+)"/g)) {
      assert.ok(instructions.includes(`id="${id}"`), id);
    }
    const ids = [...html.matchAll(/\sid="([^"]+)"/g)].map(m => m[1]);
    assert.equal(new Set(ids).size, ids.length, home);
    const [, script, hash] = html.match(/<script src="(\/pins\.([a-f0-9]{12})\.js)" defer>/);
    assert.equal(createHash('sha256').update(await readFile(join(output, script))).digest('hex').slice(0, 12), hash);
    assert.doesNotMatch(html, /id="pin-selection"/);
    assert.equal(html.match(/data-source="/g).length, 3);
    assert.match(html, /id="pin-btn"/);
    assert.match(html, /id="togglepins">[^<]+/);
    // Editable notes preserve source whitespace. Extra newlines hide the itinerary.
    assert.match(html, /spellcheck="false" aria-label="[^"]+">10:00[^\n]+<br \/>10:30[^\n]+<br \/>13:00[^\n]+<\/div>/);
    assert.match(html, /id="arrange">[^<]+/);
  }
});

test('scrolling instructions are independent of the demo in English and Simplified Chinese', async () => {
  for (const { lang, home, guide } of routes.filter(({ path, home }) => path === home)) {
    const html = await htmlFor(home);
    const instructions = await htmlFor(guide);
    const section = instructions.split('id="scroll"')[1].split('</section>')[0];
    const demo = JSON.parse(html.match(/<script id="demo-copy"[^>]*>([^<]+)<\/script>/)[1]);
    if (lang === 'en' || lang === 'zh-CN') {
      assert.equal(section.match(/<li>/g)?.length, 4, lang);
      assert.match(section, lang === 'zh-CN' ? /guide-scroll-zh-CN\.png/ : /guide-scroll\.png/);
      assert.match(section, /<figcaption>(Web demo|网页演示)/);
      assert.match(section, /⌥⇧4/);
      assert.match(section, /⌘V/);
      assert.match(section, /last match|上次衔接处/);
      const heading = section.match(/<h2[^>]*>([^<]+)<\/h2>/)[1];
      assert.notEqual(heading, demo.scrollLabel);
      assert.ok(html.includes(`href="${guide}#scroll">${heading}`), home);
    } else {
      assert.ok(section.includes(demo.scrollLabel), lang);
      assert.ok(section.includes(demo.scrollHint), lang);
    }
  }
});

test('all localizations include demo feedback and accessible demo control names', async () => {
  const english = await htmlFor('/');
  const englishDemo = JSON.parse(english.match(/id="demo-copy" type="application\/json">([^<]+)<\/script>/)[1]);
  for (const { lang, home, path } of routes.filter(({ path, home }) => path === home)) {
    const html = await htmlFor(path);
    const demo = JSON.parse(html.match(/id="demo-copy" type="application\/json">([^<]+)<\/script>/)[1]);
    assert.deepEqual(Object.keys(demo).sort(), Object.keys(englishDemo).sort(), lang);
    const { targets, ...labels } = demo;
    for (const [key, value] of Object.entries(labels)) assert.ok(value.trim(), `${lang}: ${key}`);
    assert.equal(new Set(targets.map(t => t.lang)).size, languages.length - 1);
    assert.ok(targets.every(t => t.language && t.first && t.second));
    assert.ok(targets.some(t => t.lang === lang && t.first === demo.first));
    assert.match(html, /data-step="redact"[^>]*aria-controls="redact-panel"/, lang);
    assert.match(html, /data-step="ocr"[^>]*aria-controls="ocr-panel"/, lang);
    for (const step of ['capture', 'markup']) {
      const panel = html.split(`data-panel="${step}"`)[1].split('data-panel=')[0];
      assert.match(panel, /<button[^>]*data-jump="redact"[^>]*aria-label="[^"]+"/, `${lang}: ${step}`);
    }
    assert.match(html, /data-jump="markup" data-markup-tool="text"[^>]*aria-label="[^"]+"/, lang);
    assert.match(html, /data-panel="redact" id="redact-panel"[^>]*hidden/, lang);
    assert.match(html, /data-panel="recents" id="recents-panel">/, lang);
    assert.match(html, /data-mask-style="mosaic" aria-pressed="true"/, lang);
    assert.match(html, /data-mask-style="solid" aria-pressed="false"/, lang);
    if (lang === 'en') continue;
    for (const key of ['scrollHint', 'scrollLabel', 'searchLabel', 'scrollDone', 'noResults']) {
      assert.notEqual(demo[key], englishDemo[key], lang);
    }
    assert.notEqual(demo.captureHint, englishDemo.captureHint, lang);
    assert.notEqual(demo.markupTextHint, englishDemo.markupTextHint, lang);
    assert.notEqual(demo.ocrHint, englishDemo.ocrHint, lang);
    assert.notEqual(demo.redactHint, englishDemo.redactHint, lang);
    assert.doesNotMatch(html, /aria-label="(?:Reset|Confirm|Stroke style|Text style|Pin preview|Pin screenshot)"/, lang);
  }
});

async function headerFixture() {
  const script = await readFile(join(output, 'header.js'), 'utf8');
  const badge = { hidden: true };
  const count = { textContent: '' };
  const menuHandlers = new Map();
  const documentHandlers = new Map();
  const option = {};
  const trigger = { focus() { this.focused = true; } };
  const menu = {
    open: false,
    querySelector: () => trigger,
    contains: (target) => target === trigger || target === option,
    addEventListener: (name, handler) => menuHandlers.set(name, handler),
  };
  const elements = { 'nav-language': menu, 'github-stars': badge, 'github-star-count': count };
  const document = {
    documentElement: { lang: 'de' },
    getElementById: (id) => elements[id],
    addEventListener: (name, handler) => documentHandlers.set(name, handler),
  };
  const run = (fetch) => runInNewContext(script, { document, fetch, AbortSignal });

  return { run, badge, count, menu, menuHandlers, documentHandlers, trigger, option };
}

test('header shows the real star count and keeps the fallback for missing or invalid data', async () => {
  const { run, badge, count } = await headerFixture();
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
});

test('language links survive Safari focus loss before a tap, but dismiss on outside focus, click or Escape', async () => {
  const { run, menu, menuHandlers, documentHandlers, trigger, option } = await headerFixture();
  await run(async () => ({ ok: false }));

  menu.open = true;
  menuHandlers.get('focusout')({ target: trigger, relatedTarget: null });
  assert.equal(menu.open, true, 'the tapped option must still be visible when Safari dispatches click');
  documentHandlers.get('click')({ target: option });
  assert.equal(menu.open, true);
  menuHandlers.get('focusout')({ target: trigger, relatedTarget: option });
  assert.equal(menu.open, true);
  menuHandlers.get('focusout')({ target: option, relatedTarget: {} });
  assert.equal(menu.open, false);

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

test('redaction wipes on first entry and reverses from the current position', async () => {
  const html = await htmlFor('/');
  const src = html.match(/<script src="(\/demo\.[a-f0-9]+\.js)" defer>/)[1];
  const script = await readFile(join(output, src), 'utf8');
  const makeControl = (dataset = {}) => ({
    dataset, style: {}, handlers: {}, attributes: {},
    addEventListener(type, handler) { this.handlers[type] = handler; },
    setAttribute(key, value) { this.attributes[key] = value; },
    getAttribute(key) { return this.attributes[key]; },
  });
  const redactTab = makeControl({ step: 'redact' });
  const captureTab = makeControl({ step: 'capture' });
  const transition = [];
  let cancelled = 0;
  let currentClip = 'inset(0 0% 0 0)';
  const mask = {
    animate: (frames, options) => transition.push({ frames, duration: options.duration }),
    getAnimations: () => [{ cancel: () => { cancelled += 1; } }],
  };
  const target = makeControl();
  target.querySelector = () => mask;
  target.setAttribute('aria-pressed', 'true');
  const demo = { querySelectorAll: (selector) => selector === '.redaction-target' ? [target] : [] };
  const reducedMotion = { matches: false };
  runInNewContext(script, {
    document: {
      getElementById(id) {
        if (id === 'demo-copy') return { textContent: '{}' };
        if (id === 'redaction-demo') return demo;
        return makeControl();
      },
      querySelectorAll: (selector) => selector === '.wb-tab' ? [captureTab, redactTab] : [],
    },
    matchMedia: () => reducedMotion,
    getComputedStyle: () => ({ clipPath: currentClip }),
  });
  const hidden = 'inset(0 100% 0 0)';
  const shown = 'inset(0 0% 0 0)';

  redactTab.handlers.click();
  assert.equal(transition[0].frames[0].clipPath, hidden);
  assert.equal(transition[0].frames[1].clipPath, shown);
  assert.equal(transition[0].duration, 180);

  target.handlers.click();
  assert.equal(target.getAttribute('aria-pressed'), 'false');
  assert.equal(transition[1].frames[0].clipPath, shown);
  assert.equal(transition[1].frames[1].clipPath, hidden);

  currentClip = 'inset(0 40% 0 0)';
  target.handlers.click();
  assert.equal(target.getAttribute('aria-pressed'), 'true');
  assert.equal(transition[2].frames[0].clipPath, currentClip);
  assert.equal(transition[2].frames[1].clipPath, shown);
  assert.equal(cancelled, 3);

  captureTab.handlers.click();
  redactTab.handlers.click();
  assert.equal(transition.length, 3);
  reducedMotion.matches = true;
  target.handlers.click();
  assert.equal(target.getAttribute('aria-pressed'), 'false');
  assert.equal(transition.length, 3);
});

test('the workbench copies the preview as PNG and OCR as text, with failure feedback', async () => {
  const html = await htmlFor('/');
  const src = html.match(/<script src="(\/demo\.[a-f0-9]+\.js)" defer>/)[1];
  const script = await readFile(join(output, src), 'utf8');
  const copy = JSON.parse(html.match(/id="demo-copy" type="application\/json">([^<]+)<\/script>/)[1]);
  assert.match(html, /<svg[^>]+id="preview-sample"/);
  assert.match(html, /<pre[^>]+id="ocr-sample"/);

  const text = 'Screenshot sample\n第二行';
  const blob = new Blob(['preview'], { type: 'image/png' });
  const elements = new Map();
  const writes = [];
  let deny = false;
  const getElement = (id) => {
    if (!elements.has(id)) {
      elements.set(id, {
        id,
        textContent: '',
        style: {},
        dataset: {},
        handlers: {},
        addEventListener(event, handler) { this.handlers[event] = handler; },
        querySelectorAll: () => [],
      });
    }
    return elements.get(id);
  };
  getElement('demo-copy').textContent = JSON.stringify(copy);
  getElement('ocr-sample').textContent = `  ${text}\n`;
  const serializedAttrs = {};
  Object.assign(getElement('preview-sample'), {
    viewBox: { baseVal: { width: 240, height: 78 } },
    getAttribute: () => null,
    cloneNode() {
      return {
        viewBox: this.viewBox,
        setAttribute(k, v) { serializedAttrs[k] = v; },
      };
    },
  });
  runInNewContext(script, {
    document: {
      getElementById: getElement,
      querySelectorAll: () => [],
      createElement(tag) {
        assert.equal(tag, 'canvas');
        return {
          getContext: () => ({ fillRect() {}, drawImage() {} }),
          toBlob(callback, type) {
            assert.equal(type, 'image/png');
            assert.equal(this.width, 720);
            assert.equal(this.height, 234);
            callback(blob);
          },
        };
      },
    },
    navigator: {
      clipboard: {
        async write([item]) {
          assert.equal(await item.data['image/png'], blob);
          if (deny) throw new Error('Clipboard denied');
          writes.push(blob);
        },
        async writeText(value) {
          if (deny) throw new Error('Clipboard denied');
          writes.push(value);
        },
      },
    },
    ClipboardItem: class { constructor(data) { this.data = data; } },
    XMLSerializer: class { serializeToString() { return '<svg/>'; } },
    Image: class { async decode() {} },
    matchMedia: () => ({ matches: false }),
    setTimeout: () => 1,
    clearTimeout() {},
  });
  const buttons = [getElement('preview-copy-btn'), getElement('ocr-copy-btn'), getElement('copy-translation')];
  for (const button of buttons) {
    await button.handlers.click();
    assert.equal(button.textContent, copy.copied);
  }
  assert.deepEqual(writes, [blob, text, copy.first + '\n\n' + copy.second]);
  assert.deepEqual(serializedAttrs, { width: '240', height: '78' });
  const target = getElement('target-language');
  const alternate = copy.targets.find(t => t.lang === 'ja');
  target.value = alternate.lang;
  const translated = getElement('translated');
  translated.children = [{}, {}];
  target.handlers.change();
  assert.equal(translated.lang, 'ja');
  assert.equal(translated.children[1].textContent, alternate.second);
  await getElement('copy-translation').handlers.click();
  assert.equal(writes.pop(), alternate.first + '\n\n' + alternate.second);
  deny = true;
  for (const button of buttons) {
    await button.handlers.click();
    assert.equal(button.textContent, copy.copyFailed);
  }
  assert.deepEqual(writes, [blob, text, copy.first + '\n\n' + copy.second]);
  assert.deepEqual(serializedAttrs, { width: '240', height: '78' });
});

async function workbench({ drawing = false } = {}) {
  const html = await htmlFor('/');
  const src = html.match(/<script src="(\/demo\.[a-f0-9]+\.js)" defer>/)[1];
  const script = await readFile(join(output, src), 'utf8');
  const copy = JSON.parse(html.match(/id="demo-copy" type="application\/json">([^<]+)<\/script>/)[1]);
  const makeControl = (dataset = {}) => ({
    dataset,
    style: { setProperty(name, value) { this[name] = value; } },
    focus() {},
    closest: () => null,
    setPointerCapture() {},
    scrollIntoView() {},
    hidden: false,
    textContent: '',
    handlers: {},
    attributes: {},
    classes: new Set(),
    classList: {
      add(name) { this.owner.classes.add(name); },
      remove(name) { this.owner.classes.delete(name); },
      toggle(name, force) {
        if (force) this.owner.classes.add(name);
        else this.owner.classes.delete(name);
      },
    },
    addEventListener(type, handler) { this.handlers[type] = handler; },
    setAttribute(key, value) { this.attributes[key] = value; },
    getAttribute(key) { return this.attributes[key]; },
    querySelectorAll: () => [],
  });
  const elements = new Map();
  const getElement = (id) => {
    if (!elements.has(id)) {
      const node = makeControl();
      node.classList.owner = node;
      elements.set(id, node);
    }
    return elements.get(id);
  };
  getElement('demo-copy').textContent = JSON.stringify(copy);
  const stage = getElement('cap-stage');
  stage.clientWidth = 1000;
  stage.clientHeight = 500;
  const front = Object.assign(getElement('front-window'), { offsetLeft: 40, offsetTop: 40, offsetWidth: 920, offsetHeight: 420 });
  const back = Object.assign(getElement('back-window'), { offsetLeft: 10, offsetTop: 10, offsetWidth: 400, offsetHeight: 200 });
  const pairs = ['1','2','1','2'].map((pair, i) => {
    const button = getElement('pair-' + i);
    button.dataset.pair = pair;
    return button;
  });
  const translateTab = makeControl({ step: 'translate' });
  const markupTab = makeControl({ step: 'markup' });
  const ocrTab = makeControl({ step: 'ocr' });
  const fontSize24 = makeControl({ textSize: '24' });
  const indigoSwatch = makeControl({ textColor: '#5145CD' });
  const modes = Object.fromEntries(['region', 'window', 'scroll'].map(cmode => [cmode, makeControl({ cmode })]));
  const rows = ['504 Timeout', 'Hall B2', 'Light'].map(textContent => ({ querySelector: () => ({ textContent }) }));
  if (drawing) {
    const ink = getElement('drawing');
    ink.ownerSVGElement = getElement('chart');
    ink.ownerSVGElement.getScreenCTM = () => ({ inverse() {} });
    ink.querySelector = selector => getElement(selector);
    getElement('handles').children = [makeControl({handle: 'start'}), makeControl({handle: 'end'})];
    const rect = getElement('markup-rect');
    Object.assign(rect.attributes, { x: '392', y: '14', width: '198', height: '42', rx: '4', ry: '4' });
    for (const kind of ['arrow','pen']) {
      const path = getElement('[data-ink="' + kind + '"]');
      path.dataset.ink = kind;
      path.setAttribute('stroke', '#EB3741');
      path.setAttribute('stroke-width', '2.6');
    }
    getElement('preview-sample').querySelector = key => getElement('preview-' + key);
  }
  runInNewContext(script, {
    structuredClone,
    DOMPoint: class {
      constructor(x, y) { this.x = x; this.y = y; }
      matrixTransform() { return this; }
    },
    document: {
      getElementById: getElement,
      querySelectorAll(selector) {
        if (selector === '.cap-window') return [front, back];
        if (selector === '.cmode-btn') return Object.values(modes);
        if (selector === '.recent-row') return rows;
        if (selector === '[data-pair]') return pairs;
        if (selector === '.wb-tab') return [markupTab, ocrTab, translateTab];
        if (selector === '.text-size-btn') return [fontSize24];
        if (selector === '.text-swatch-btn') return [indigoSwatch];
        return [];
      },
    },
    matchMedia: () => ({ matches: false }),
  });

  return { getElement, copy, pairs, translateTab, markupTab, ocrTab, fontSize24, indigoSwatch, modes, rows };
}

test('selection moves and resizes within the canvas, with keyboard and window safeguards', async () => {
  const { getElement, modes } = await workbench();
  const stage = getElement('cap-stage');
  const box = getElement('cap-box');
  const badge = getElement('cap-badge');
  stage.getBoundingClientRect = () => ({ left: 0, top: 0, width: 1000, height: 500 });
  box.contains = target => target === box;
  const drag = (target, x, y, toX, toY) => {
    const pointer = { target, pointerId: 1, button: 0, isPrimary: true };
    stage.handlers.pointerdown({ ...pointer, clientX: x, clientY: y });
    stage.handlers.pointermove({ ...pointer, clientX: toX, clientY: toY });
    stage.handlers.pointerup(pointer);
  };
  drag(stage, 50, 50, 550, 300);
  assert.equal(badge.textContent, '640 × 360');
  drag(box, 200, 200, 1050, 550);
  assert.equal(box.style.left, '50%');
  assert.equal(box.style.top, '50%');
  assert.equal(getElement('cap-toolbar-wrap').style.bottom, 'auto');
  assert.equal(badge.textContent, '640 × 360');
  drag({ dataset: { edge: 'nw' }, closest: () => null }, 500, 250, 250, 125);
  assert.equal(badge.textContent, '960 × 540');
  const key = (key, shiftKey) => stage.handlers.keydown({ target: stage, key, shiftKey, preventDefault() {} });
  key('ArrowLeft', true);
  assert.equal(badge.textContent, '950 × 540');
  key('ArrowRight', false);
  assert.ok(parseFloat(box.style.left) > 25);
  modes.window.handlers.click();
  assert.equal(getElement('cap-scroll').hidden, true);
  key('ArrowRight', true);
  assert.equal(badge.textContent, '1178 × 605');
  getElement('back-window').handlers.click();
  assert.equal(badge.textContent, '512 × 288');
  assert.equal(stage.dataset.back, 'true');
  getElement('front-window').handlers.click();
  assert.equal(stage.dataset.back, 'false');
  modes.region.handlers.click();
  assert.equal(badge.textContent, '950 × 540');
});

test('scrolling only adds newly exposed content, then finishes and resets', async () => {
  const { getElement, copy } = await workbench();
  const frame = getElement('scroll-frame');
  const preview = getElement('stitched');
  const finish = getElement('scroll-finish');
  Object.assign(frame, { clientHeight: 240, clientWidth: 320, scrollHeight: 960, firstElementChild: getElement('page') });
  getElement('cap-scroll').handlers.click();
  assert.equal(finish.disabled, true);
  assert.equal(preview.getAttribute('viewBox'), '0 0 640 480');
  frame.scrollTop = 240;
  frame.handlers.scroll();
  assert.equal(finish.disabled, false);
  assert.equal(preview.getAttribute('viewBox'), '0 0 640 960');
  frame.scrollTop = 20;
  frame.handlers.scroll();
  assert.equal(preview.getAttribute('viewBox'), '0 0 640 960');
  finish.handlers.click();
  assert.equal(getElement('cap-stage').hidden, true);
  assert.equal(getElement('wb-status').textContent, copy.scrollDone);
  getElement('scroll-reset').handlers.click();
  assert.equal(getElement('cap-stage').hidden, false);
  assert.equal(getElement('scroll-preview').hidden, true);
  assert.equal(getElement('cap-toolbar-wrap').hidden, false);
});

test('recent search filters the text visible in sample images and recovers from no matches', async () => {
  const { getElement, rows } = await workbench();
  const search = getElement('recent-search');
  search.value = '  tImeOut  ';
  search.handlers.input();
  assert.deepEqual(rows.map(row => row.hidden), [false, true, true]);
  search.value = '404';
  search.handlers.input();
  assert.equal(getElement('recent-empty').hidden, false);
  getElement('recent-clear').handlers.click();
  assert.equal(search.value, '');
  assert.equal(getElement('recent-empty').hidden, true);
  assert.ok(rows.every(row => !row.hidden));
});

test('the markup workbench toggles between text and shape tools and updates text styles', async () => {
  const { getElement, copy, markupTab, ocrTab, fontSize24, indigoSwatch } = await workbench();
  // Lower-right toolbar alignment is applied on initial selection.
  assert.equal(getElement('cap-toolbar-wrap').style['--toolbar-right'], '10.00%');

  // Switch to Markup tab (starts in Text mode).
  markupTab.handlers.click();
  assert.equal(getElement('edit-status').textContent, copy.markupTextHint);
  assert.equal(getElement('markup-text-strip').hidden, false);
  assert.equal(getElement('markup-shape-strip').hidden, true);

  // Cycle font, size, and color on inline text annotation.
  getElement('markup-font-btn').handlers.click();
  assert.equal(getElement('markup-text').dataset.font, 'mono');
  assert.equal(getElement('markup-font-btn').textContent, 'SF Mono ▾');
  fontSize24.handlers.click();
  assert.equal(getElement('markup-text').style.fontSize, '24px');
  indigoSwatch.handlers.click();
  assert.equal(getElement('markup-text').style.color, '#5145CD');

  // Switching modes must not leave a stale selected shape.
  getElement('markup-ellipse').handlers.click();
  assert.equal(getElement('markup-ellipse').getAttribute('aria-pressed'), 'true');
  getElement('markup-tool-text').handlers.click();
  assert.equal(getElement('markup-ellipse').getAttribute('aria-pressed'), 'false');

  // Switch to Shape tool.
  getElement('markup-tool-shape').handlers.click();
  assert.equal(getElement('markup-demo').dataset.markupTool, 'shape');
  assert.equal(getElement('markup-text-strip').hidden, true);
  assert.equal(getElement('markup-shape-strip').hidden, false);
  assert.equal(getElement('edit-status').textContent, copy.markupHint);

  getElement('markup-ellipse').handlers.click();
  assert.equal(getElement('markup-rect').getAttribute('rx'), '99');
  const captureStatus = getElement('wb-status').textContent;
  ocrTab.handlers.click();
  assert.equal(getElement('edit-status').textContent, copy.ocrHint);
  assert.equal(getElement('wb-status').textContent, captureStatus);
  assert.equal(ocrTab.getAttribute('aria-pressed'), 'true');
});

test('PostHog tracks pageviews and download activations on every locale when configured', async (t) => {
  const directory = await copyWebsite();
  t.after(() => rm(directory, { recursive: true, force: true }));
  const token = 'phc_sniptick_test';
  const host = 'https://eu.i.posthog.com';
  await runBuild(directory, { POSTHOG_PROJECT_TOKEN: token, POSTHOG_HOST: host, VERCEL_ENV: 'production' });
  const dist = join(directory, 'dist');
  const script = await readFile(join(dist, 'analytics.js'), 'utf8');
  for (const path of policies) {
    assert.doesNotMatch(await readFile(join(dist, path, 'index.html'), 'utf8'), /analytics\.js|data-project-token/);
  }

  for (const route of routes) {
    const pageUrl = site + route.path;
    const html = await readFile(join(dist, route.path, 'index.html'), 'utf8');
    const tags = [...html.matchAll(/<script src="\/analytics\.js" defer data-project-token="([^"]+)" data-capture-url="([^"]+)"><\/script>/g)];
    assert.equal(tags.length, 1, route.path);
    const [, projectToken, captureUrl] = tags[0];
    assert.equal(projectToken, token);
    assert.equal(captureUrl, `${host}/i/v0/e/`);

    const downloads = [...html.matchAll(/<a\b[^>]* href="([^"]+)" data-posthog-download="([^"]+)"/g)];
    const placements = route.path === route.guide ? ['guide'] : ['hero', 'bottom'];
    assert.deepEqual(downloads.map(([, href, placement]) => [href, placement]), placements.map((placement) => [release, placement]), route.path);

    const links = placements.map((placement) => ({
      dataset: { posthogDownload: placement },
      handlers: new Map(),
      addEventListener(type, handler) { this.handlers.set(type, handler); },
    }));
    const events = [];
    const startedAt = Date.parse('2026-12-09T09:00:00.123Z');
    const sessionLimit = 24 * 60 * 60 * 1000;
    const distinctId = '12345678-1234-4234-8234-123456789abc';
    let now = startedAt;
    runInNewContext(script, {
      document: {
        currentScript: { dataset: { projectToken, captureUrl } },
        documentElement: { lang: route.lang },
        querySelector(selector) {
          assert.equal(selector, 'link[rel="canonical"]');
          return { href: pageUrl };
        },
        querySelectorAll(selector) {
          assert.equal(selector, 'a[data-posthog-download]');
          return links;
        },
      },
      crypto: { randomUUID: () => distinctId },
      Date: class extends Date { static now() { return now; } },
      URL,
      fetch(url, options) {
        assert.equal(url, captureUrl);
        assert.equal(options.method, 'POST');
        assert.equal(options.headers['Content-Type'], 'application/json');
        assert.equal(options.keepalive, true);
        assert.equal(options.credentials, 'omit');
        assert.equal(options.referrerPolicy, 'no-referrer');
        events.push(JSON.parse(options.body));
        return Promise.reject(new Error('network unavailable'));
      },
    });

    function sessionIdFor(payload, startedAt) {
      const sessionId = payload.properties.$session_id;
      assert.match(sessionId ?? '', /^[\da-f]{8}-[\da-f]{4}-7[\da-f]{3}-[89ab][\da-f]{3}-[\da-f]{12}$/);
      assert.equal(Number.parseInt(sessionId.slice(0, 13).replace('-', ''), 16), startedAt);
      return sessionId;
    }

    const sessionId = sessionIdFor(events[0], startedAt);
    const expected = (event, properties = {}) => ({
      api_key: token,
      event,
      distinct_id: distinctId,
      timestamp: new Date(now).toISOString(),
      properties: {
        $current_url: pageUrl,
        $host: 'sniptick.soaring-labs.com',
        $pathname: route.path,
        $session_id: sessionId,
        $process_person_profile: false,
        $geoip_disable: true,
        language: route.lang,
        ...properties,
      },
    });
    assert.deepEqual(events, [expected('$pageview')]);
    now = startedAt + 5_000;
    for (const link of links) {
      link.handlers.get('click')({ type: 'click', button: 0 });
      link.handlers.get('auxclick')({ type: 'auxclick', button: 1 });
      link.handlers.get('auxclick')({ type: 'auxclick', button: 2 });
      link.handlers.get('click')({ type: 'click', button: 0, defaultPrevented: true });
    }
    assert.deepEqual(events.slice(1), placements.flatMap((placement) => [
      expected('download_clicked', { placement }),
      expected('download_clicked', { placement }),
    ]));

    now = startedAt + sessionLimit;
    links[0].handlers.get('click')({ type: 'click', button: 0 });
    const nextSessionId = sessionIdFor(events.at(-1), now);
    assert.notEqual(nextSessionId, sessionId);
    assert.deepEqual(events.at(-1), expected('download_clicked', {
      placement: placements[0],
      $session_id: nextSessionId,
    }));
  }
});

test('PostHog stays off in unconfigured and preview builds and rejects private keys', async (t) => {
  for (const { path } of routes) assert.doesNotMatch(await htmlFor(path), /<script src="\/analytics\.js"/, path);

  const directory = await copyWebsite();
  t.after(() => rm(directory, { recursive: true, force: true }));
  const config = { POSTHOG_PROJECT_TOKEN: 'phc_sniptick_test', POSTHOG_HOST: 'https://us.i.posthog.com' };
  await runBuild(directory, { ...config, VERCEL_ENV: 'preview' });
  assert.doesNotMatch(await readFile(join(directory, 'dist', 'index.html'), 'utf8'), /analytics\.js|phc_sniptick_test/);
  await assert.rejects(runBuild(directory, { ...config, POSTHOG_PROJECT_TOKEN: 'phx_private_test' }), /public PostHog project token/);
  await assert.rejects(runBuild(directory, { ...config, POSTHOG_HOST: 'http://us.i.posthog.com' }), /HTTPS ingestion origin/);
});

test('every landing page renders the public Homebrew command with localized copy controls', async () => {
  await access(join(output, 'homebrew.js'));
  const extractBrew = (html, routePath) => {
    const label = html.match(/id="brew-install-label">([^<]+)</)?.[1];
    const command = html.match(/<code id="brew-command">([^<]+)<\/code>/)?.[1];
    const copyText = html.match(/class="brew-copy-label">([^<]+)</)?.[1];
    const button = html.match(/<button\b[^>]*id="brew-copy-btn"[^>]*>/)?.[0];
    assert.ok(label && command && copyText && button, routePath);
    assert.match(button, /\bhidden\b/, routePath);
    const attr = (name) => button.match(new RegExp(`${name}="([^"]+)"`))?.[1];
    return {
      label,
      command,
      copyText,
      copyLabel: attr('data-copy-label'),
      copiedLabel: attr('data-copied-label'),
      failedLabel: attr('data-failed-label'),
      copiedStatus: attr('data-copied-status'),
      failedStatus: attr('data-failed-status'),
      describedBy: attr('aria-describedby'),
    };
  };

  const english = extractBrew(await htmlFor('/'), '/');
  for (const { lang, home, path } of routes.filter(({ path, home }) => path === home)) {
    const html = await htmlFor(path);
    const brew = extractBrew(html, path);
    assert.equal(brew.command, homebrewCommand, lang);
    assert.equal(brew.copyText, brew.copyLabel, lang);
    assert.equal(brew.describedBy, 'brew-install-label brew-command brew-compatibility', lang);
    const compatibility = html.match(/id="brew-compatibility">([^<]+)</)?.[1] ?? '';
    for (const detail of ['macOS 14', 'macOS 13', 'DMG']) {
      assert.ok(compatibility.includes(detail), `${lang}: ${detail}`);
    }
    assert.ok(html.includes('<script src="/homebrew.js" defer></script>'), lang);
    assert.ok(html.includes('<p class="brew-status" id="brew-status" role="status" aria-live="polite"></p>'), lang);
    assert.ok(html.indexOf('data-posthog-download="hero"') < html.indexOf('id="brew-command"'), lang);
    for (const key of ['label', 'copyLabel', 'copiedLabel', 'failedLabel', 'copiedStatus', 'failedStatus']) {
      assert.ok(brew[key]?.trim(), `${lang}: ${key}`);
    }
    if (lang === 'en') continue;
    for (const key of ['label', 'copyLabel', 'copiedLabel', 'failedLabel', 'copiedStatus', 'failedStatus']) {
      assert.notEqual(brew[key], english[key], `${lang}: ${key}`);
    }
  }
});

test('homebrew copy script handles clipboard success, fallback copy, and failure feedback', async () => {
  const script = await readFile(join(output, 'homebrew.js'), 'utf8');

  function mount({ clipboard, execCommandResult = false, withExecCommand = false }) {
    const container = { dataset: { state: 'idle' } };
    const labelEl = { textContent: 'Copy' };
    const handlers = new Map();
    const button = {
      hidden: true,
      dataset: {
        state: 'idle',
        copyLabel: 'Copy',
        copiedLabel: 'Copied',
        failedLabel: 'Copy failed',
        copiedStatus: 'Copied the Homebrew install command.',
        failedStatus: 'Could not copy automatically. Select the command and press ⌘C.',
      },
      focused: false,
      focus() { this.focused = true; },
      querySelector(selector) { return selector === '.brew-copy-label' ? labelEl : null; },
      addEventListener(name, handler) { handlers.set(name, handler); },
    };
    const commandEl = { textContent: homebrewCommand };
    const statusEl = { textContent: '' };
    const selectedNodes = [];
    const range = { selectNodeContents(node) { selectedNodes.push(node); } };
    const addedRanges = [];
    const selection = {
      cleared: false,
      removeAllRanges() { this.cleared = true; },
      addRange(r) { addedRanges.push(r); },
    };
    const textareas = [];
    const body = {
      appended: [],
      appendChild(node) { this.appended.push(node); },
    };
    const timers = [];
    const document = {
      body,
      querySelector: (selector) => (selector === '[data-homebrew-install]' ? container : null),
      getElementById: (id) => ({ 'brew-copy-btn': button, 'brew-command': commandEl, 'brew-status': statusEl })[id],
      createRange: () => range,
      createElement(tag) {
        assert.equal(tag, 'textarea');
        const node = {
          value: '',
          style: {},
          attrs: {},
          removed: false,
          selected: false,
          setAttribute(k, v) { this.attrs[k] = v; },
          focus() { this.focused = true; },
          select() { this.selected = true; },
          remove() { this.removed = true; },
        };
        textareas.push(node);
        return node;
      },
      ...(withExecCommand ? { execCommand: (cmd) => (cmd === 'copy' ? execCommandResult : false) } : {}),
    };
    runInNewContext(script, {
      document,
      navigator: clipboard ? { clipboard } : {},
      window: { getSelection: () => selection },
      setTimeout(fn, ms) {
        const entry = { fn, ms, cleared: false };
        timers.push(entry);
        return entry;
      },
      clearTimeout(entry) {
        if (entry) entry.cleared = true;
      },
    });
    return { container, button, labelEl, statusEl, handlers, selectedNodes, addedRanges, selection, textareas, timers };
  }

  // 1. Async Clipboard API success + auto-reset
  const copiedValues = [];
  const ok = mount({
    clipboard: { writeText: async (text) => { copiedValues.push(text); } },
  });
  assert.equal(ok.button.hidden, false);
  await ok.handlers.get('click')();
  assert.deepEqual(copiedValues, [homebrewCommand]);
  assert.equal(ok.container.dataset.state, 'copied');
  assert.equal(ok.button.dataset.state, 'copied');
  assert.equal(ok.labelEl.textContent, 'Copied');
  assert.equal(ok.statusEl.textContent, 'Copied the Homebrew install command.');
  assert.equal(ok.timers.length, 1);
  ok.timers[0].fn();
  assert.equal(ok.container.dataset.state, 'idle');
  assert.equal(ok.button.dataset.state, 'idle');
  assert.equal(ok.labelEl.textContent, 'Copy');
  assert.equal(ok.statusEl.textContent, '');

  // 2. Clipboard failure -> visible/live error state + selects command text
  const fail = mount({
    clipboard: { writeText: async () => { throw new Error('permission denied'); } },
    withExecCommand: true,
    execCommandResult: false,
  });
  await fail.handlers.get('click')();
  assert.equal(fail.container.dataset.state, 'error');
  assert.equal(fail.button.dataset.state, 'error');
  assert.equal(fail.labelEl.textContent, 'Copy failed');
  assert.equal(fail.statusEl.textContent, 'Could not copy automatically. Select the command and press ⌘C.');
  assert.equal(fail.selection.cleared, true);
  assert.equal(fail.addedRanges.length, 1);
  assert.equal(fail.selectedNodes.length, 1);
  assert.equal(fail.textareas.length, 1);
  assert.equal(fail.textareas[0].removed, true);

  // 3. Fallback execCommand copy when navigator.clipboard is unavailable
  const fallback = mount({
    clipboard: null,
    withExecCommand: true,
    execCommandResult: true,
  });
  await fallback.handlers.get('click')();
  assert.equal(fallback.container.dataset.state, 'copied');
  assert.equal(fallback.button.dataset.state, 'copied');
  assert.equal(fallback.labelEl.textContent, 'Copied');
  assert.equal(fallback.textareas.length, 1);
  assert.equal(fallback.textareas[0].value, homebrewCommand);
  assert.equal(fallback.textareas[0].selected, true);
  assert.equal(fallback.textareas[0].removed, true);
  assert.equal(fallback.button.focused, true);
});

test('pins demo manages multiple pins, distinct slots, visibility toggle, and temporary copy feedback', async () => {
  const html = await htmlFor('/');
  const src = html.match(/<script src="(\/pins\.[a-f0-9]+\.js)" defer>/)[1];
  const script = await readFile(join(output, src), 'utf8');
  const copy = JSON.parse(html.match(/id="demo-copy" type="application\/json">([^<]+)<\/script>/)[1]);

  function makeNode(tag = 'div', props = {}) {
    const node = {
      tagName: tag.toUpperCase(),
      className: '',
      dataset: {},
      style: {},
      attributes: {},
      children: [],
      childNodes: [],
      hidden: false,
      disabled: false,
      textContent: '',
      offsetLeft: 0,
      offsetTop: 0,
      offsetWidth: 260,
      offsetHeight: 190,
      clientWidth: 1000,
      clientHeight: 418,
      handlers: {},
      classList: { contains: (c) => node.className.split(/\s+/).includes(c) },
      append(...items) {
        for (const item of items) {
          if (item?.isFragment) this.children.push(...item.children);
          else if (item) this.children.push(item);
        }
      },
      replaceChildren(...items) {
        this.children = [];
        this.append(...items);
      },
      remove() {
        const list = pinLayer.children;
        const idx = list.indexOf(this);
        if (idx >= 0) list.splice(idx, 1);
      },
      cloneNode() {
        const clone = makeNode(tag, { ...props, viewBox: this.viewBox, textContent: this.textContent });
        clone.className = this.className;
        clone.children = this.children.map((c) => c.cloneNode(true));
        clone.childNodes = clone.children;
        clone.isFragment = this.isFragment;
        return clone;
      },
      setAttribute(k, v) { this.attributes[k] = v; },
      getAttribute(k) { return this.attributes[k]; },
      removeAttribute(k) { delete this.attributes[k]; },
      focus() { activeElement = this; },
      blur() { if (activeElement === this) activeElement = null; },
      scrollIntoView() {},
      closest() { return null; },
      getBoundingClientRect() { return { left: 0, top: 0, width: this.offsetWidth, height: this.offsetHeight }; },
      addEventListener(type, fn) { this.handlers[type] = fn; },
      querySelector(sel) {
        const all = this.querySelectorAll(sel);
        return all[0] ?? null;
      },
      querySelectorAll(sel) {
        const parts = sel.split(',').map((s) => s.trim());
        const out = [];
        const walk = (el) => {
          for (const child of el.children) {
            if (parts.some((p) => matches(child, p))) out.push(child);
            walk(child);
          }
        };
        walk(this);
        return out;
      },
      ...props,
    };
    return node;
  }

  function matches(el, sel) {
    if (sel === '[contenteditable]') return el.contentEditable;
    if (sel === '.pinpic svg' || sel === 'svg') return el.tagName === 'SVG';
    if (sel === '#preview-sample') return el.id === 'preview-sample';
    if (sel === '.pinbar button:last-child') return el.tagName === 'BUTTON' && el.isLast;
    if (sel === '.pinbar button') return el.tagName === 'BUTTON' && el.inPinbar;
    if (sel === '.pinbar span') return el.tagName === 'SPAN' && el.inPinbar;
    if (sel.startsWith('.')) return el.className.split(/\s+/).includes(sel.slice(1));
    if (sel.startsWith('[')) return Object.hasOwn(el.attributes, sel.slice(1, -1));
    return el.tagName === sel.toUpperCase();
  }

  let activeElement = null;
  const note = makeNode('div', { contentEditable: true });
  const desk = makeNode('div', { id: 'desk', clientWidth: 1000, clientHeight: 418 });
  desk.append(note);
  const pinLayer = makeNode('div', { id: 'pin-layer' });
  const toggle = makeNode('button', { id: 'togglepins' });
  const arrange = makeNode('button', { id: 'arrange' });
  const pinMsg = makeNode('span', { id: 'pinmsg' });
  const floatCard = makeNode('div', { id: 'float-card' });
  const pinBtn = makeNode('button', { id: 'pin-btn', firstElementChild: makeNode('svg') });
  const previewSample = makeNode('svg', { id: 'preview-sample', viewBox: { baseVal: { width: 240, height: 78 } } });
  const attachBtn = makeNode('button', { id: 'attach' });
  const issueDoc = makeNode('div', { className: 'issue-doc' });
  attachBtn.closest = () => issueDoc;
  const saveSample = makeNode('button', { id: 'save-sample' });
  const recentGraphBtn = makeNode('button', { dataset: { source: 'graph' } });

  const pinCardTpl = {
    content: (() => {
      const frag = makeNode('template', { isFragment: true });
      const pic = makeNode('div', { className: 'pinpic' });
      const grip = makeNode('div', { className: 'grip' });
      const fix = makeNode('button', { className: 'fix' });
      const rem = makeNode('button', { className: 'remove' });
      const bar = makeNode('div', { className: 'pinbar' });
      bar.append(
        makeNode('span', { inPinbar: true }),
        makeNode('button', { inPinbar: true }),
        makeNode('button', { inPinbar: true, isLast: true }),
      );
      frag.append(pic, grip, fix, rem, bar);
      return frag;
    })(),
  };
  const makeArtTpl = (w, h) => ({
    content: (() => {
      const frag = makeNode('template', { isFragment: true });
      frag.append(makeNode('svg', { viewBox: { baseVal: { width: w, height: h } } }));
      return frag;
    })(),
  });

  const byId = {
    desk,
    'pin-layer': pinLayer,
    togglepins: toggle,
    arrange,
    pinmsg: pinMsg,
    'float-card': floatCard,
    'pin-btn': pinBtn,
    'preview-sample': previewSample,
    attach: attachBtn,
    'save-sample': saveSample,
    'pin-card': pinCardTpl,
    art: makeArtTpl(410, 242),
    hall: makeArtTpl(410, 222),
  };

  const timers = [];
  let clipboardFail = false;
  runInNewContext(script, {
    copy,
    capBox: makeNode('div', { offsetWidth: 320, offsetHeight: 200 }),
    capStage: makeNode('div', { querySelectorAll: () => [] }),
    svgSamplePNG: async () => new Blob(['png'], { type: 'image/png' }),
    ClipboardItem: class { constructor(data) { this.data = data; } },
    navigator: {
      clipboard: {
        async write() {
          if (clipboardFail) throw new Error('denied');
        },
      },
    },
    document: {
      get activeElement() { return activeElement; },
      getElementById: (id) => byId[id],
      querySelectorAll: (sel) => (sel === '[data-source]' ? [pinBtn, recentGraphBtn] : []),
      createElement: (tag) => makeNode(tag),
      createElementNS: (_, tag) => makeNode(tag, { viewBox: { baseVal: { width: 320, height: 200 } } }),
      createTextNode: (text) => ({ text }),
    },
    window: { addEventListener() {} },
    matchMedia: () => ({ matches: true }),
    setTimeout(fn, ms) {
      const t = { fn, ms, cleared: false };
      timers.push(t);
      return t;
    },
    clearTimeout(t) { if (t) t.cleared = true; },
  });

  // Initial reset mounts art and hall pins.
  assert.deepEqual(pinLayer.children.map((c) => c.dataset.key), ['art', 'hall']);

  const flush = () => new Promise((resolve) => setImmediate(resolve));

  // Pin from the preview and copy from its pin bar.
  pinBtn.handlers.click();
  const graphPin = pinLayer.children.find(c => c.dataset.key === 'graph');
  assert.ok(graphPin);
  graphPin.querySelector('.pinbar button').onclick();
  await flush();
  assert.equal(pinMsg.textContent, copy.copied);
  timers.at(-1).fn();
  assert.equal(pinMsg.textContent, copy.movePins);

  // Failed copy feedback also recovers automatically.
  clipboardFail = true;
  graphPin.querySelector('.pinbar button').onclick();
  await flush();
  assert.equal(pinMsg.textContent, copy.copyFailed);
  timers.at(-1).fn();
  assert.equal(pinMsg.textContent, copy.movePins);

  // Hide and show all pins.
  toggle.onclick();
  assert.equal(pinLayer.hidden, true);
  assert.equal(toggle.textContent, copy.showPins);
  toggle.onclick();
  assert.equal(pinLayer.hidden, false);
  assert.equal(toggle.textContent, copy.hidePins);

  // Clicking empty desk blurs focused grip.
  assert.ok(activeElement?.classList.contains('grip'));
  desk.handlers.pointerdown({ target: desk });
  assert.equal(activeElement, null);
});

test('split release offers both DMGs on every download page, with optional macOS hints', async () => {
  const dir = await copyWebsite();
  try {
    await runBuild(dir, { SNIPTICK_RELEASE_VERSION: '0.6.1' });
    const base = release.replace('/latest', '/download/v0.6.1/SnipTick-v0.6.1-macos-');
    for (const route of routes) {
      const html = await readFile(join(dir, 'dist', route.path, 'index.html'), 'utf8');
      const count = route.path === route.home ? 2 : route.path === route.guide ? 1 : 0;
      for (const arch of ['arm64', 'amd64']) {
        assert.equal(html.split(base + arch + '.dmg').length - 1, count, route.path);
      }
      assert.equal(html.includes('/download.'), Boolean(count));
    }
    for (const { path } of routes) {
      const html = await readFile(join(dir, 'dist', path, 'index.html'), 'utf8');
      assert.doesNotMatch(html, /windows-.*-setup\.exe|id="sync"|\[\[#/, path);
    }
    await runBuild(dir, { SNIPTICK_RELEASE_VERSION: '0.8.0' });
    for (const { path, home } of routes) {
      const html = await readFile(join(dir, 'dist', path, 'index.html'), 'utf8');
      const base = release.replace('/latest', '/download/v0.8.0/SnipTick-v0.8.0-');
      for (const file of ['macos-arm64.dmg', 'macos-amd64.dmg', 'windows-arm64-setup.exe', 'windows-x64-setup.exe']) {
        assert.equal(html.split(base + file).length - 1, path === home ? 2 : 1, path + file);
      }
      assert.ok(html.includes('/blob/v0.8.0/docs/windows.md#'));
      assert.doesNotMatch(html, /\[\[[#\/]?\w+\]\]|undefined/, path);
      assert.match(html, /<title>[^<]*Windows[^<]*<\/title>/, path);
      assert.ok(html.includes('id="sync"'), path);
      assert.ok(html.includes('href="' + home + (path === home ? 'guide/' : '') + '#sync"'), path);
      if (path === home) {
        assert.match(html, /src="\/sync\.[a-f0-9]+\.js"/);
        assert.match(html, /data-capture="[^"]+" data-paste="[^"]+" data-reset="[^"]+"/);
      } else {
        assert.match(html, /Authenticode/);
      }
    }
    const script = await readFile(join(dir, 'dist/download.js'), 'utf8');
    for (const [architecture, target] of [['arm', 'arm64'], ['x86', 'amd64'], ['', null], [undefined, null]]) {
      const link = { href: release, textContent: 'Download', querySelector: () => null };
      const document = {
        querySelector: (selector) => selector === `a[data-arch="${architecture}"]` ? { href: base + target + '.dmg' } : null,
        querySelectorAll: () => [link],
      };
      const userAgentData = architecture === undefined ? undefined : {
        platform: 'macOS', getHighEntropyValues: async () => ({ architecture }),
      };
      await runInNewContext(script, { document, navigator: { userAgentData } });
      assert.equal(link.href, target ? base + target + '.dmg' : release);
    }
  } finally {
    await rm(dir, { recursive: true, force: true });
  }
});

test('translation pairs match across languages and Compare only hides the source', async () => {
  for (const { home, guide } of routes.filter(route => route.home === route.path)) {
    const html = await htmlFor(home);
    const panel = html.split('id="translate-panel"')[1].split('id="ocr-panel"')[0];
    assert.deepEqual([...panel.matchAll(/data-pair="(.)"/g)].map(m => m[1]), ['1','2','1','2']);
    assert.match(panel, /id="original" lang="(en|zh-CN)"/);
    assert.ok((await htmlFor(guide)).includes('href="' + home + '#translate"'));
    assert.doesNotMatch(panel, /undefined|<input/);
  }
  const { getElement, translateTab, pairs, copy } = await workbench();
  translateTab.handlers.click();
  assert.equal(getElement('edit-status').textContent, copy.compareHint);
  pairs[1].handlers.click();
  assert.deepEqual(pairs.map(p => p.classes.has('paired')), [false,true,false,true]);
  const compare = getElement('compare');
  compare.handlers.click();
  assert.equal(getElement('original').hidden, true);
  assert.equal(compare.getAttribute('aria-pressed'), 'false');
  assert.ok(pairs.every(p => !p.classes.has('paired')));
  compare.handlers.click();
  assert.equal(getElement('original').hidden, false);
  pairs[2].handlers.focus();
  assert.deepEqual(pairs.map(p => p.classes.has('paired')), [true,false,true,false]);
});

test('dragging an arrow updates the preview and undo restores its endpoints', async () => {
  const { getElement } = await workbench({ drawing: true });
  const chart = getElement('chart');
  const line = getElement('[data-ink="arrow"]');
  const preview = getElement('preview-[data-ink="arrow"]');
  const end = getElement('handles').children[1];
  const original = line.getAttribute('d');
  chart.handlers.pointerdown({
    pointerId: 1, button: 0, target: end, clientX: 378, clientY: 39, preventDefault() {},
  });
  chart.handlers.pointermove({ pointerId: 1, clientX: 342, clientY: 25 });
  chart.handlers.lostpointercapture({ pointerId: 1 });
  assert.equal(end.getAttribute('cx'), 342);
  assert.notEqual(line.getAttribute('d'), original);
  assert.equal(line.getAttribute('d'), preview.getAttribute('d'));
  getElement('markup-undo').handlers.click();
  assert.equal(line.getAttribute('d'), original);
  assert.equal(preview.getAttribute('d'), original);
});

test('Device Sync demo can paste and reset without a browser clipboard', async () => {
  let click;
  const button = {
    hidden: true, dataset: { capture: 'Capture', paste: 'Paste', reset: 'Reset' },
    addEventListener(type, handler) { assert.equal(type, 'click'); click = handler; },
  };
  const status = { dataset: { done: 'Pasted' } };
  const demo = { dataset: {}, querySelector: selector => selector === 'button' ? button : status };
  const script = await readFile(new URL('./sync.js', import.meta.url), 'utf8');
  runInNewContext(script, { document: { querySelector: selector => selector === '.handoff-demo' ? demo : null } });
  assert.equal(button.hidden, false);
  assert.match(button.textContent, /Capture/);
  click();
  assert.equal(demo.dataset.step, 'copied');
  assert.match(button.textContent, /Paste/);
  click();
  assert.equal(demo.dataset.step, 'done');
  assert.equal(status.textContent, 'Pasted');
  assert.match(button.textContent, /Reset/);
  click();
  assert.equal(demo.dataset.step, 'ready');
  assert.equal(status.textContent, '');
});
