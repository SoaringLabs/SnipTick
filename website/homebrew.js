(() => {
  const container = document.querySelector('[data-homebrew-install]');
  const button = document.getElementById('brew-copy-btn');
  const commandEl = document.getElementById('brew-command');
  const statusEl = document.getElementById('brew-status');
  if (!container || !button || !commandEl || !statusEl) return;

  const labelEl = button.querySelector('.brew-copy-label') || button;
  const command = commandEl.textContent.trim();
  const { copyLabel, copiedLabel, failedLabel, copiedStatus, failedStatus } = button.dataset;
  let resetTimer = null;

  function setState(state, buttonText, statusText) {
    if (resetTimer) {
      clearTimeout(resetTimer);
      resetTimer = null;
    }
    container.dataset.state = state;
    button.dataset.state = state;
    labelEl.textContent = buttonText;
    statusEl.textContent = statusText;
  }

  function selectCommand() {
    if (typeof window === 'undefined' || !window.getSelection || !document.createRange) return;
    try {
      const range = document.createRange();
      range.selectNodeContents(commandEl);
      const selection = window.getSelection();
      selection.removeAllRanges();
      selection.addRange(range);
    } catch {
      // Selection is a best-effort fallback when clipboard access fails.
    }
  }

  function fallbackCopy(text) {
    if (typeof document.execCommand !== 'function' || !document.createElement || !document.body) {
      return false;
    }
    const textarea = document.createElement('textarea');
    textarea.value = text;
    textarea.setAttribute('readonly', '');
    textarea.style.position = 'fixed';
    textarea.style.opacity = '0';
    textarea.style.pointerEvents = 'none';
    document.body.appendChild(textarea);
    try {
      textarea.focus({ preventScroll: true });
      textarea.select();
      return document.execCommand('copy') === true;
    } catch {
      return false;
    } finally {
      textarea.remove();
      if (typeof button.focus === 'function') button.focus({ preventScroll: true });
    }
  }

  async function copyCommand() {
    if (typeof navigator !== 'undefined' && navigator.clipboard && typeof navigator.clipboard.writeText === 'function') {
      try {
        await navigator.clipboard.writeText(command);
        return true;
      } catch {
        // Fall through to legacy execCommand copy.
      }
    }
    return fallbackCopy(command);
  }

  button.addEventListener('click', async () => {
    statusEl.textContent = '';
    const copied = await copyCommand();
    if (copied) {
      setState('copied', copiedLabel, copiedStatus);
      resetTimer = setTimeout(() => {
        container.dataset.state = 'idle';
        button.dataset.state = 'idle';
        labelEl.textContent = copyLabel;
        statusEl.textContent = '';
        resetTimer = null;
      }, 2000);
      return;
    }

    selectCommand();
    setState('error', failedLabel, failedStatus);
  });
  button.hidden = false;
})();
