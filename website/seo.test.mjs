import assert from 'node:assert/strict';
import { execFile } from 'node:child_process';
import { access, cp, mkdtemp, readFile, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { basename, join } from 'node:path';
import { after, before, test } from 'node:test';
import { fileURLToPath } from 'node:url';
import { promisify } from 'node:util';

const site = 'https://sniptick.soaring-labs.com';
const release = 'https://github.com/SoaringLabs/SnipTick/releases/latest';
const routes = [
  { path: '/', lang: 'en', hreflang: 'en', alternate: '/zh-CN/', fallback: '/', guide: '/guide/' },
  { path: '/zh-CN/', lang: 'zh-CN', hreflang: 'zh-Hans', alternate: '/', fallback: '/', guide: '/zh-CN/guide/' },
  { path: '/guide/', lang: 'en', hreflang: 'en', alternate: '/zh-CN/guide/', fallback: '/guide/', guide: '/guide/' },
  { path: '/zh-CN/guide/', lang: 'zh-CN', hreflang: 'zh-Hans', alternate: '/guide/', fallback: '/guide/', guide: '/zh-CN/guide/' },
];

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
    const alternate = routes.find(({ path }) => path === route.alternate);
    assert.ok(html.includes(`<html lang="${route.lang}">`), route.path);
    assert.deepEqual([...html.matchAll(/<link rel="canonical" href="([^"]+)">/g)].map(([, url]) => url), [canonical]);
    assert.deepEqual(
      Object.fromEntries([...html.matchAll(/<link rel="alternate" hreflang="([^"]+)" href="([^"]+)">/g)].map(([, language, url]) => [language, url])),
      { [route.hreflang]: canonical, [alternate.hreflang]: site + alternate.path, 'x-default': site + route.fallback },
    );
    assert.ok(html.includes(`hreflang="${alternate.hreflang}" href="${alternate.path}"`), route.path);
    assert.ok(html.includes(`<meta property="og:url" content="${canonical}">`), route.path);
    assert.ok(html.includes(`<meta name="twitter:title" content="${title}">`), route.path);
    assert.ok(html.includes(`<meta name="twitter:description" content="${description}">`), route.path);
    const shareImage = `/assets/share-${route.lang}.jpg`;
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

test('sitemap lists the four canonical pages and robots.txt points to it', async () => {
  const sitemap = await readFile(join(output, 'sitemap.xml'), 'utf8');
  const robots = await readFile(join(output, 'robots.txt'), 'utf8');
  assert.deepEqual([...sitemap.matchAll(/<loc>([^<]+)<\/loc>/g)].map(([, url]) => url), routes.map(({ path }) => site + path));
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

test('the guide and its navigation work from static HTML, with the demo confined to home pages', async () => {
  for (const route of routes.filter(({ path, guide }) => path !== guide)) {
    const home = await htmlFor(route.path);
    const guide = await htmlFor(route.guide);
    assert.ok(home.includes(`href="${route.guide}"`), route.path);
    assert.ok(home.includes('<script src="/demo.js" defer></script>'), route.path);
    assert.ok(guide.includes(`href="${route.path}#workbench"`), route.guide);
    assert.ok(guide.includes(`href="${release}"`), route.guide);
    assert.doesNotMatch(guide, /<script[^>]+src=/);
    for (const id of ['install', 'capture', 'save', 'ocr']) {
      assert.ok(guide.includes(`href="#${id}"`) && guide.includes(`id="${id}"`), route.guide);
    }
    const images = [...guide.matchAll(/<img src="(\/assets\/guide-[^"]+)".+?loading="lazy".+?alt="[^"]+"/g)];
    assert.equal(images.length, 2);
    await Promise.all(images.map(([, src]) => access(join(output, src))));
  }
});
