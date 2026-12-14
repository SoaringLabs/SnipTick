const languageMenu = document.getElementById('nav-language');
const languageTrigger = languageMenu.querySelector('summary');

document.addEventListener('click', (event) => {
  if (!languageMenu.contains(event.target)) languageMenu.open = false;
});
languageMenu.addEventListener('focusout', (event) => {
  // iOS Safari blurs the summary before a tapped link receives its click.
  if (event.relatedTarget && !languageMenu.contains(event.relatedTarget)) languageMenu.open = false;
});
languageMenu.addEventListener('keydown', (event) => {
  if (event.key !== 'Escape' || !languageMenu.open) return;
  languageMenu.open = false;
  languageTrigger.focus();
});

async function showGitHubStars() {
  try {
    const response = await fetch('https://api.github.com/repos/SoaringLabs/SnipTick', {
      referrerPolicy: 'no-referrer',
      signal: AbortSignal.timeout(4000),
    });
    if (!response.ok) return;
    const { stargazers_count: count } = await response.json();
    if (!Number.isSafeInteger(count) || count < 0) return;

    document.getElementById('github-star-count').textContent = new Intl.NumberFormat(document.documentElement.lang).format(count);
    document.getElementById('github-stars').hidden = false;
  } catch {
    // The GitHub link still works when the API is unavailable.
  }
}

showGitHubStars();
