import { cp, mkdir, readFile, writeFile } from 'node:fs/promises';
import { locales } from './copy.mjs';

const site = 'https://sniptick.soaring-labs.com';
const file = (path) => new URL(path, import.meta.url);
const template = await readFile(file('page.html'), 'utf8');
const entities = { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' };
const escapeHtml = (value) => value.replace(/[&<>"]/g, (character) => entities[character]);

await mkdir(file('dist/'), { recursive: true });
await Promise.all(['assets', 'styles.css', 'demo.js'].map((path) => (
  cp(file(path), file(`dist/${path}`), { recursive: true })
)));

await Promise.all(locales.map(async (locale) => {
  const destination = file(`dist${locale.path}`);
  const values = { ...locale.demo, ...locale, canonical: site + locale.path };
  const html = template.replace(/\[\[(\w+)\]\]/g, (_, name) => {
    if (name === 'demoCopyJson') return JSON.stringify(locale.demo).replaceAll('<', '\\u003c');
    if (!Object.hasOwn(values, name)) throw new Error(`Missing ${locale.lang} copy for ${name}`);
    return escapeHtml(values[name]);
  });

  await mkdir(destination, { recursive: true });
  await writeFile(new URL('index.html', destination), html);
}));

const urls = locales.map(({ path }) => `  <url><loc>${site}${path}</loc></url>`).join('\n');
await writeFile(file('dist/sitemap.xml'), `<?xml version="1.0" encoding="UTF-8"?>\n<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">\n${urls}\n</urlset>\n`);
await writeFile(file('dist/robots.txt'), `User-agent: *\nAllow: /\nSitemap: ${site}/sitemap.xml\n`);
