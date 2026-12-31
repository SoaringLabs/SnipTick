import { toolsCopy } from './tools-copy.mjs';
import { createHash } from 'node:crypto';
import { cp, mkdir, readFile, writeFile } from 'node:fs/promises';
import { homeCopy } from './home-copy.mjs';
import { privacyCopy } from './privacy-copy.mjs';
import { locales } from './copy.mjs';

const site = 'https://sniptick.soaring-labs.com';
const organization = 'https://github.com/SoaringLabs';
const repository = organization + '/SnipTick';
// Keep production on the published release until all Mac and Windows packages are public.
const version = process.env.SNIPTICK_RELEASE_VERSION || '0.6.0';
if (!/^\d+\.\d+\.\d+$/.test(version)) throw new Error('Invalid SnipTick release version');
const [major, minor] = version.split('.').map(Number);
const hasWindows = major > 0 || minor >= 8;
const updatedTime = '2026-12-31T00:00:00Z';
const updatedDate = updatedTime.slice(0, 10);
const releaseUrl = repository + '/releases/latest';
function windowsDownloads(lang) {
  if (!hasWindows) return '';
  const base = repository + '/releases/download/v' + version + '/SnipTick-v' + version + '-windows-';
  const guide = repository + '/blob/v' + version + '/docs/windows.md' + (lang === 'zh-CN' ? '#简体中文' : '#install');
  const label = { 'zh-CN': '安装指南', 'zh-TW': '安裝指南', ja: 'ガイド', ko: '설치 안내', de: 'Anleitung', es: 'Guía', fr: 'Guide', 'pt-BR': 'Guia', ru: 'Инструкция' }[lang] ?? 'Setup guide';
  return `<span class="download-options windows-downloads">Windows <a class="text-link" href="${base}x64-setup.exe">x64</a> · <a class="text-link" href="${base}arm64-setup.exe">ARM64</a> · <a class="text-link" href="${guide}">${label}</a></span>`;
}

function downloadLinks(lang) {
  if (version === '0.6.0') return '';
  const base = repository + '/releases/download/v' + version + '/SnipTick-v' + version + '-macos-';
  const apple = lang === 'zh-CN' ? 'Apple 芯片' : lang === 'zh-TW' ? 'Apple 晶片' : 'Apple silicon';
  return `<span class="download-options"><a class="text-link" data-arch="arm" href="${base}arm64.dmg">${apple}</a> · <a class="text-link" data-arch="x86" href="${base}amd64.dmg">Intel</a></span>`;
}

const homebrewCommand = 'brew install --cask soaringlabs/tap/sniptick';
const file = (path) => new URL(path, import.meta.url);
const read = (path) => readFile(file(path), 'utf8');
const [layout, home, guide, privacy] = await Promise.all(['layout.html', 'page.html', 'guide.html', 'privacy.html'].map(read));
const entities = { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' };
const escapeHtml = (value) => value.replace(/[&<>"]/g, (character) => entities[character]);
const scriptJson = (value) => JSON.stringify(value).replaceAll('<', '\\u003c');

function postHogScript(env) {
  if (env.VERCEL_ENV && env.VERCEL_ENV !== 'production') return '';

  const token = env.POSTHOG_PROJECT_TOKEN?.trim() ?? '';
  const host = env.POSTHOG_HOST?.trim() ?? '';
  if (!token && !host) return '';
  if (!/^phc_[\w-]+$/.test(token)) {
    throw new Error('POSTHOG_PROJECT_TOKEN must be a public PostHog project token (phc_…).');
  }

  if (!URL.canParse(host)) throw new Error('POSTHOG_HOST must be an HTTPS ingestion origin.');
  const url = new URL(host);
  if (url.protocol !== 'https:' || url.href !== `${url.origin}/`) {
    throw new Error('POSTHOG_HOST must be an HTTPS ingestion origin.');
  }

  const endpoint = escapeHtml(new URL('/i/v0/e/', url).href);
  return `<script src="/analytics.js" defer data-project-token="${token}" data-capture-url="${endpoint}"></script>`;
}

function render(template, values, markup = {}) {
  return template.replace(/\[\[(\w+)\]\]/g, (_, name) => {
    if (Object.hasOwn(markup, name)) return markup[name];
    if (!Object.hasOwn(values, name)) throw new Error(`Missing ${values.lang} copy for ${name}`);
    return escapeHtml(values[name]);
  });
}

function renderScrollInstructions(locale) {
  const { scrollSteps, scrollTrouble, scrollAlt, scrollCaption } = locale.guide;
  if (!scrollSteps) return `<p>${escapeHtml(locale.demo.scrollHint)}</p>`;

  const scrollSrc = locale.lang === 'zh-CN' ? '/assets/guide-scroll-zh-CN.png' : '/assets/guide-scroll.png';
  const items = scrollSteps.map((step) => `<li>${escapeHtml(step)}</li>`).join('');
  return `<ol>${items}</ol>
        <p>${escapeHtml(scrollTrouble)}</p>
        <figure>
          <img src="${scrollSrc}" width="1078" height="541" loading="lazy" decoding="async" alt="${escapeHtml(scrollAlt)}">
          <figcaption>${escapeHtml(scrollCaption)}</figcaption>
        </figure>`;
}

function renderPolicySections(sections) {
  return sections.map(([title, ...paragraphs]) => `
      <section class="guide-section">
        <h2>${escapeHtml(title)}</h2>
        ${paragraphs.map((text) => `<p>${escapeHtml(text)}</p>`).join('\n        ')}
      </section>`).join('\n');
}

const routeGroups = [
  { template: home, isHome: true, pages: locales.map((locale) => ({ locale, path: locale.path, copy: locale })) },
  {
    template: guide,
    isHome: false,
    pages: locales.map((locale) => ({
      locale,
      path: locale.path + 'guide/',
      copy: locale.guide,
    })),
  },
  {
    template: privacy,
    isHome: false,
    pages: locales.filter(({ lang }) => privacyCopy[lang]).map((locale) => ({
      locale,
      path: locale.path + 'privacy/',
      copy: privacyCopy[locale.lang],
    })),
  },
];

const websiteId = site + '/#website';
const appId = site + '/#app';
const publisherId = site + '/#publisher';

function structuredData({ locale, copy }, canonical, isHome) {
  const page = {
    '@type': 'WebPage',
    '@id': canonical + '#page',
    url: canonical,
    name: copy.title,
    description: copy.description,
    inLanguage: locale.hreflang,
    dateModified: updatedTime,
    isPartOf: { '@id': websiteId },
    publisher: { '@id': publisherId },
    [isHome ? 'mainEntity' : 'about']: { '@id': appId },
  };
  const graph = [page];
  if (isHome) {
    graph.push(
      {
        '@type': 'WebSite',
        '@id': websiteId,
        name: 'SnipTick',
        url: site + '/',
        publisher: { '@id': publisherId },
      },
      {
        '@type': 'Organization',
        '@id': publisherId,
        name: 'Soaring Labs',
        url: organization,
        logo: site + '/assets/sniptick.png',
        brand: { '@type': 'Brand', name: 'SnipTick', url: site + '/' },
        sameAs: [repository],
      },
      {
        '@type': 'SoftwareApplication',
        '@id': appId,
        name: 'SnipTick',
        url: site + '/',
        description: copy.description,
        featureList: [
          locale.demo.scrollLabel,
          locale.spec02Title,
          locale.specRedactTitle,
          locale.spec04Title,
          toolsCopy[locale.lang].translate,
          homeCopy[locale.lang].pinsTitle,
          locale.specRecentsTitle,
        ],
        softwareVersion: version,
        downloadUrl: releaseUrl,
        applicationCategory: 'UtilitiesApplication',
        operatingSystem: hasWindows ? ['macOS 13.0 or later', 'Windows 10 version 2004 or later'] : 'macOS 13.0 or later',
        processorRequirements: hasWindows ? 'x64 or ARM64' : 'Apple silicon or Intel',
        screenshot: site + '/assets/guide-capture.png',
        sameAs: repository,
        brand: { '@type': 'Brand', name: 'SnipTick', url: site + '/' },
        author: { '@id': publisherId },
        publisher: { '@id': publisherId },
        softwareHelp: { '@id': site + locale.path + 'guide/#page' },
        isAccessibleForFree: true,
        license: repository + '/blob/main/LICENSE',
        offers: { '@type': 'Offer', price: 0, priceCurrency: 'USD', url: releaseUrl },
      },
    );
  }
  return scriptJson({ '@context': 'https://schema.org', '@graph': graph });
}

async function buildVersionedAsset(path) {
  const contents = await readFile(file(path));
  const hash = createHash('sha256').update(contents).digest('hex').slice(0, 12);
  const [name, extension] = path.split('.');
  const versionedPath = `${name}.${hash}.${extension}`;
  // Keep the original URL available for pages already open from prior deployments.
  await Promise.all([path, versionedPath].map((filename) => writeFile(file(`dist/${filename}`), contents)));
  return `/${versionedPath}`;
}

const analyticsScript = postHogScript(process.env);
await mkdir(file('dist/'), { recursive: true });
const [stylesheetPath, demoPath, pinsPath, headerPath, downloadPath] = await Promise.all([
  buildVersionedAsset('styles.css'),
  buildVersionedAsset('demo.js'),
  buildVersionedAsset('pins.js'),
  buildVersionedAsset('header.js'),
  buildVersionedAsset('download.js'),
  ...['assets', 'homebrew.js', 'analytics.js'].map((path) => (
    cp(file(path), file(`dist/${path}`), { recursive: true })
  )),
]);

for (const { template, isHome, pages } of routeGroups) {
  const isPolicy = template === privacy;
  const alternates = [...pages.map(({ locale, path }) => [locale.hreflang, path]), ['x-default', pages[0].path]];
  const alternateLinks = alternates.map(([lang, path]) => (
    `<link rel="alternate" hreflang="${lang}" href="${site}${path}">`
  )).join('\n');

  for (const page of pages) {
    const { locale, path, copy } = page;
    const canonical = site + path;
    const sourceLanguage = locale.lang === 'en' ? 'zh-CN' : 'en';
    const sample = toolsCopy[sourceLanguage];
    const privacyLang = privacyCopy[locale.lang] ? locale.lang : 'en';
    const contentMarkup = {
      downloadLinks: downloadLinks(locale.lang),
      windowsDownloads: windowsDownloads(locale.lang),
    };
    if (isPolicy) contentMarkup.policySections = renderPolicySections(copy.sections);
    if (template === guide) contentMarkup.scrollInstructions = renderScrollInstructions(locale);
    const values = {
      ...locale.demo,
      ...locale,
      ...copy,
      ...homeCopy[locale.lang],
      ...toolsCopy[locale.lang],
      ...(hasWindows ? { platformCell: 'macOS 13.0+ · Windows 10 (2004)+' } : {}),
      sourceLanguage,
      source: sample.language,
      sourceFirst: sample.first,
      sourceSecond: sample.second,
      captureName: locale.tabCapture.replace(/^01\s*/, ''),
      editName: locale.tabMarkup.replace(/^02\s*/, ''),
      previewName: locale.tabPreview.replace(/^04\s*/, ''),
      ocrName: locale.tabOcr.replace(/^05\s*/, ''),
      canonical,
      updatedTime,
      currentLanguageName: locale.lang === 'pt-BR' ? 'Português' : locale.languageName,
      homePath: locale.path,
      scrollHeading: locale.guide.scrollHeading ?? locale.demo.scrollLabel,
      saveGuide: locale.guide.saveHeading,
      privacyPath: privacyLang === 'en' ? '/privacy/' : locale.path + 'privacy/',
      privacyLang,
      privacyLabel: privacyCopy[privacyLang].heading,
      guidePath: locale.path + 'guide/',
      guidePinsImage: locale.lang === 'zh-CN' ? '/assets/guide-pins-zh-CN.png' : '/assets/guide-pins.png',
      shareUrl: site + '/assets/share-' + locale.shareImage + '.jpg',
      version,
      releaseUrl,
      homebrewCommand,
      stylesheetPath,
      headerPath,
    };
    const languageOptions = [...pages].sort((a, b) => a.locale.order - b.locale.order).map(({ locale: option, path: optionPath }) => {
      const current = optionPath === path ? ' aria-current="page"' : '';
      const check = current ? '<span class="language-check" aria-hidden="true">✓</span>' : '';
      return `<li><a lang="${option.lang}" hreflang="${option.hreflang}" href="${optionPath}"${current}>${escapeHtml(option.languageName)}${check}</a></li>`;
    }).join('\n');
    const ogAlternates = pages.filter((candidate) => candidate !== page).map(({ locale: option }) => (
      `<meta property="og:locale:alternate" content="${option.ogLocale}">`
    )).join('\n');
    const html = render(layout, values, {
      alternateLinks,
      languageOptions,
      ogAlternates,
      structuredData: structuredData(page, canonical, isHome),
      content: render(template, values, contentMarkup),
      privacyCurrent: isPolicy ? ' aria-current="page"' : '',
      guideCurrent: isHome || isPolicy ? '' : ' aria-current="page"',
      downloadScript: !isPolicy && contentMarkup.downloadLinks ? `<script src="${downloadPath}" defer></script>` : '',
      analyticsScript: isPolicy ? '' : analyticsScript,
      pageScripts: isHome
        ? `<script id="demo-copy" type="application/json">${scriptJson({
          ...locale.demo,
          ...homeCopy[locale.lang],
          markupHint: toolsCopy[locale.lang].editHelp,
          compareHint: toolsCopy[locale.lang].compareHint,
          first: toolsCopy[locale.lang].first,
          second: toolsCopy[locale.lang].second,
          targets: Object.entries(toolsCopy)
            .filter(([lang]) => lang !== sourceLanguage)
            .map(([lang, { language, first, second }]) => ({ lang, language, first, second })),
          pin: locale.pinPreviewLabel,
          save: locale.previewSaveBtn,
          copied: locale.homebrewCopied,
          copyFailed: locale.homebrewCopyFailed,
          systemFont: locale.systemFontLabel,
        })}</script>\n<script src="${demoPath}" defer></script>\n<script src="${pinsPath}" defer></script>\n<script src="/homebrew.js" defer></script>`
        : '',
    });

    const destination = file(`dist${path}`);
    await mkdir(destination, { recursive: true });
    await writeFile(new URL('index.html', destination), html);
  }
}

const urls = routeGroups.flatMap(({ pages }) => pages.map(({ path }) => (
  `  <url><loc>${site}${path}</loc><lastmod>${updatedDate}</lastmod></url>`
))).join('\n');
await writeFile(file('dist/sitemap.xml'), `<?xml version="1.0" encoding="UTF-8"?>\n<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">\n${urls}\n</urlset>\n`);
await writeFile(file('dist/robots.txt'), `User-agent: *\nAllow: /\nSitemap: ${site}/sitemap.xml\n`);
