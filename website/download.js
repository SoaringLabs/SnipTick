// UA strings often say Intel even on Apple silicon. Keep both links and the
// release page available when client hints are unsupported or ambiguous.
(async () => {
  const ua = navigator.userAgentData;
  if (ua?.platform !== 'macOS' || !ua.getHighEntropyValues) return;
  const { architecture } = await ua.getHighEntropyValues(['architecture']).catch(() => ({}));
  if (architecture !== 'arm' && architecture !== 'x86') return;
  const choice = document.querySelector(`a[data-arch="${architecture}"]`);
  if (!choice) return;
  for (const link of document.querySelectorAll('a[data-posthog-download]')) {
    link.href = choice.href;
    const label = link.querySelector('span') ?? link;
    label.textContent += ' · ' + choice.textContent;
  }
})();
