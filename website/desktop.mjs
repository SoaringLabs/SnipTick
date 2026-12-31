import { homeCopy } from './home-copy.mjs';
import { desktopCopy } from './desktop-copy.mjs';

export function desktopPage(locale, isHome, repository, version, escape) {
  const { lang, path, releases } = locale;
  const copy = desktopCopy[lang];
  const text = Object.fromEntries(Object.entries(copy).map(([key, value]) => [key, escape(value)]));
  const release = repository + '/releases/download/v' + version;
  const base = release + '/SnipTick-v' + version + '-';
  const windowsGuide = repository + '/blob/v' + version + '/docs/windows.md' + (lang === 'zh-CN' ? '#简体中文' : '#install');
  const apple = lang === 'zh-CN' ? 'Apple 芯片' : lang === 'zh-TW' ? 'Apple 晶片' : 'Apple silicon';
  function downloads(placement) {
    const link = (platform, file, name) =>
      `<a href="${base}${file}" data-posthog-download="${placement}" aria-label="${platform} · ${name}">${name} <span aria-hidden="true">↓</span></a>`;
    return `<div class="desktop-downloads">
      <h3>${text.downloads}</h3>
      <div class="platform"><strong>macOS <small>13.0+</small></strong>
        ${link('macOS', 'macos-arm64.dmg', apple)}${link('macOS', 'macos-amd64.dmg', 'Intel')}
      </div>
      <div class="platform"><strong>Windows <small>10 (2004)+</small></strong>
        ${link('Windows', 'windows-x64-setup.exe', 'x64')}${link('Windows', 'windows-arm64-setup.exe', 'ARM64')}
      </div>
      <div class="download-help">
        <a class="text-link" href="${windowsGuide}">${text.windowsGuide} ↗</a>
        <a class="text-link" href="${release}/SHA256SUMS.txt">SHA-256 ↗</a>
        <a class="text-link" href="${repository}/releases/tag/v${version}">${escape(releases)} ↗</a>
      </div>
    </div>`;
  }
  const demo = `<section class="handoff" id="sync" aria-labelledby="sync-heading">
    <div class="handoff-copy">
      <div class="chapter-kicker mono">${text.sync}</div>
      <h2 id="sync-heading">${text.example}</h2>
      <p class="chapter-desc">${text.detail}</p>
      <a class="text-link" href="${path}guide/#sync">${text.setup} →</a>
    </div>
    <div class="handoff-demo" data-step="ready">
      <div class="handoff-pair" aria-hidden="true">
        <div class="sync-screen"><div class="sync-bar"><i></i>Mac</div><div class="sync-source"><span></span></div></div>
        <svg class="sync-arrow" viewBox="0 0 32 20" fill="none" stroke="currentColor" stroke-width="2"><path d="M1 10h28M20 2l9 8-9 8"/></svg>
        <div class="sync-screen"><div class="sync-bar">Windows <b>−　□　×</b></div>
          <div class="sync-target"><span>Ctrl + V</span><img src="/assets/sync-coast.svg" width="480" height="300" alt=""></div>
        </div>
      </div>
      <div class="sync-actions">
        <button hidden type="button" data-capture="${text.capture}" data-paste="${text.paste}" data-reset="${escape(homeCopy[lang].resetDemo)}"></button>
        <span role="status" data-done="${text.done}"></span>
      </div>
    </div>
  </section>`;
  return {
    copy: {
      title: isHome ? 'SnipTick — ' + copy.title : copy.guide + ' | SnipTick',
      description: isHome ? copy.title + ' · ' + copy.intro : copy.guide + ' · ' + copy.example + ' ' + copy.detail,
      ...(isHome ? {
        headlineTop: copy.headlineTop, headlineBottom: copy.headlineBottom,
        closingTitle: copy.downloads, closingBody: copy.intro,
      } : { heading: copy.guide, intro: copy.intro }),
    },
    markup: {
      heroCopy: `<p class="hero-copy">${text.intro}</p>
        <div class="desktop-keys">Mac <kbd class="kbd">⌥ ⇧ 4</kbd> Windows <kbd class="kbd">Alt + Shift + 4</kbd></div>`,
      heroDownloads: downloads('hero'), bottomDownloads: downloads('bottom'),
      syncDemo: demo, syncNav: `<a class="text-link" href="#sync">${text.sync}</a>`,
      guideDownload: '[[download]]',
      installDownloads: `${downloads('guide')}<h3>Windows</h3><p>${text.install} <a class="text-link" href="${release}/SHA256SUMS.txt">${text.hashes} ↗</a></p><h3>macOS</h3>`,
      syncGuide: `<section class="guide-section" id="sync" aria-labelledby="sync-title">
        <h2 id="sync-title">${text.setup}</h2><p>${text.steps}</p><p>${text.retry}</p>
        <p><a class="text-link" href="${path}#sync">${text.example} →</a></p>
      </section>`,
      captureKeys: '<p class="desktop-keys">Windows <kbd class="kbd">Alt + Shift + 4</kbd></p>',
    },
  };
}
