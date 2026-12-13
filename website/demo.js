const copy = JSON.parse(document.getElementById('demo-copy').textContent);
const reducedMotion = matchMedia('(prefers-reduced-motion: reduce)');

const cmodeGroup = document.getElementById('cmode-group');
const cmodeBtns = [...document.querySelectorAll('.cmode-btn')];
const tabs = [...document.querySelectorAll('.wb-tab')];
const panels = [...document.querySelectorAll('.wb-panel')];
const statusEl = document.getElementById('wb-status');
const shortcutEl = document.getElementById('wb-shortcut');

// Panel 01: Capture elements
const capStage = document.getElementById('cap-stage');
const capBox = document.getElementById('cap-box');
const capBadge = document.getElementById('cap-badge');
const capFlash = document.getElementById('cap-flash');
const capToolbarWrap = document.getElementById('cap-toolbar-wrap');
const capReset = document.getElementById('cap-reset');
const capConfirm = document.getElementById('cap-confirm');

// Panel 02: Markup elements (Shapes + Text)
const markupDemo = document.getElementById('markup-demo');
const markupRect = document.getElementById('markup-rect');
const markupText = document.getElementById('markup-text');
const markupToolShape = document.getElementById('markup-tool-shape');
const markupToolText = document.getElementById('markup-tool-text');
const markupShapeStrip = document.getElementById('markup-shape-strip');
const markupTextStrip = document.getElementById('markup-text-strip');
const markupFontBtn = document.getElementById('markup-font-btn');
const swatchBtns = [...document.querySelectorAll('.shape-swatch-btn')];
const widthBtns = [...document.querySelectorAll('.width-btn')];
const textSizeBtns = [...document.querySelectorAll('.text-size-btn')];
const textSwatchBtns = [...document.querySelectorAll('.text-swatch-btn')];

// Panel 03: Redaction elements
const redactionDemo = document.getElementById('redaction-demo');
const maskStyles = redactionDemo?.querySelectorAll('[data-mask-style]') ?? [];
const maskTargets = redactionDemo?.querySelectorAll('.redaction-target') ?? [];
const hiddenMask = 'inset(0 100% 0 0)';
const visibleMask = 'inset(0 0% 0 0)';
let redactionEntered = false;

// Panel 04: Preview elements
const floatCard = document.getElementById('float-card');
const pinBtn = document.getElementById('pin-btn');
const previewCopyBtn = document.getElementById('preview-copy-btn');

// Panel 05: OCR elements
const ocrCopyBtn = document.getElementById('ocr-copy-btn');

// Panel 06: Recents elements
const recentCopyBtns = [...document.querySelectorAll('.recent-copy-btn')];

const defaultSel = { x: 0.11, y: 0.22, w: 0.79, h: 0.57 };
const windowSel = { x: 0.04, y: 0.08, w: 0.92, h: 0.84 };

let activeStep = 'capture';
let captureMode = 'region';
let markupTool = 'text';
let selection = { ...defaultSel };
let drag = null;

const scrollFrame = document.getElementById('scroll-frame');
const scrollCaptions = document.querySelectorAll('[data-scroll-caption]');
const scrollPreview = document.getElementById('scroll-preview');
const stitched = document.getElementById('stitched');
const scrollActions = document.getElementById('scroll-actions');
const scrollFinish = document.getElementById('scroll-finish');
const scrollReset = document.getElementById('scroll-reset');
const resetLabel = scrollReset.textContent;
const scrollStart = document.getElementById('cap-scroll');
let capturedHeight = 0;
let finished = false;

function captureHint() {
  if (captureMode === 'scroll') return finished ? copy.scrollDone : copy.scrollHint;
  return captureMode === 'window' ? copy.windowHint : copy.captureHint;
}

// Measure the furthest exposed row in the sample SVG, independent of viewport scale.
function updateStitch() {
  if (captureMode !== 'scroll' || finished || !scrollFrame.clientHeight) return;
  const { clientHeight, clientWidth } = scrollFrame;
  // Crop the sample horizontally for tall selections so there is always room to scroll.
  const width = Math.min(640, Math.max(1, Math.round(1280 * clientWidth / clientHeight)));
  const bounds = [(640 - width) / 2, 0, width].join(' ');
  const source = scrollFrame.firstElementChild;
  if (source.getAttribute('viewBox') !== bounds + ' 1920') {
    source.setAttribute('viewBox', bounds + ' 1920');
    // Keep captions inside the cropped artwork on portrait screens.
    for (const caption of scrollCaptions) {
      const y = caption.dataset.scrollCaption;
      caption.setAttribute('transform', `translate(320 ${y}) scale(${width / 640}) translate(-320 -${y})`);
    }
  }
  const { scrollTop, scrollHeight } = scrollFrame;
  const bottom = Math.min(1, (scrollTop + clientHeight) / scrollHeight);
  capturedHeight = Math.max(capturedHeight, Math.round(1920 * bottom));
  stitched.setAttribute('viewBox', bounds + ' ' + capturedHeight);
  stitched.style.aspectRatio = width + ' / ' + capturedHeight;
  capBadge.textContent = Math.round(selection.w * 1280) + ' × ' +
    Math.round(selection.h * 720 * capturedHeight / 1920 * scrollHeight / clientHeight);
  if (scrollTop > 0) scrollFinish.disabled = false;
}

function finishScroll() {
  if (scrollFinish.disabled || captureMode !== 'scroll') return;
  updateStitch();
  finished = true;
  capStage.hidden = true;
  scrollPreview.classList.add('is-result');
  scrollFinish.hidden = true;
  scrollReset.textContent = copy.retryScroll;
  statusEl.textContent = copy.scrollDone;
  scrollReset.focus({ preventScroll: true });
  scrollPreview.scrollIntoView({ block: 'nearest' });
}

scrollFrame.addEventListener('scroll', updateStitch);
if (typeof ResizeObserver !== 'undefined') new ResizeObserver(updateStitch).observe(scrollFrame);
scrollFinish.addEventListener('click', finishScroll);
scrollStart.addEventListener('click', () => setCaptureMode('scroll'));
scrollReset.addEventListener('click', () => {
  setCaptureMode('region');
  capStage.focus({ preventScroll: true });
});

const search = document.getElementById('recent-search');
const clearSearch = document.getElementById('recent-clear');
const noResults = document.getElementById('recent-empty');
const rows = [...document.querySelectorAll('.recent-row')];
function filterRecents() {
  const query = search.value.trim().toLowerCase();
  for (const row of rows) {
    const text = row.querySelector('svg text').textContent;
    row.hidden = !text.toLowerCase().includes(query);
  }
  clearSearch.hidden = !search.value;
  noResults.hidden = rows.some(row => !row.hidden);
}
search.addEventListener('input', filterRecents);
clearSearch.addEventListener('click', () => {
  search.value = '';
  filterRecents();
  search.focus();
});

function updateSelectionBox() {
  const s = captureMode === 'window' ? windowSel : selection;
  capBox.style.left = `${s.x * 100}%`;
  capBox.style.top = `${s.y * 100}%`;
  capBox.style.width = `${s.w * 100}%`;
  capBox.style.height = `${s.h * 100}%`;

  const w = Math.round(s.w * 1280);
  const h = Math.round(s.h * 720);
  capBadge.textContent = `${w} × ${h}`;

  if (capToolbarWrap) {
    const rightPct = Math.max(2, (1 - (s.x + s.w)) * 100);
    const above = s.y + s.h > 0.85 && s.y > 0.17;
    capBadge.style.top = s.y < 0.1 || (above && s.y < 0.25) ? '7px' : '-28px';
    capBadge.style.left = s.x > 0.58 ? 'auto' : '0';
    capBadge.style.right = s.x > 0.58 ? '0' : 'auto';
    capToolbarWrap.style.top = above ? '8px' : 'auto';
    capToolbarWrap.style.bottom = above ? 'auto' : '14px';
    capToolbarWrap.style.setProperty?.('--toolbar-right', `${rightPct.toFixed(2)}%`);
  }
}

function setMarkupTool(next) {
  markupTool = next === 'shape' ? 'shape' : 'text';
  if (markupDemo) markupDemo.dataset.markupTool = markupTool;
  if (markupToolText) {
    markupToolText.setAttribute?.('aria-pressed', String(markupTool === 'text'));
    markupToolText.classList?.toggle('snp-btn-active', markupTool === 'text');
  }
  if (markupToolShape) {
    markupToolShape.setAttribute?.('aria-pressed', String(markupTool === 'shape'));
    markupToolShape.classList?.toggle('snp-btn-active', markupTool === 'shape');
  }
  if (markupTextStrip) markupTextStrip.hidden = markupTool !== 'text';
  if (markupShapeStrip) markupShapeStrip.hidden = markupTool !== 'shape';
  if (activeStep === 'markup') {
    statusEl.textContent = markupTool === 'text' ? copy.markupTextHint : copy.markupHint;
  }
}

function setStep(next) {
  drag = null;
  activeStep = next;
  for (const t of tabs) {
    t.setAttribute('aria-selected', String(t.dataset.step === next));
  }
  for (const p of panels) {
    p.hidden = p.dataset.panel !== next;
  }
  cmodeGroup.hidden = next !== 'capture';

  if (next === 'capture') {
    statusEl.textContent = captureHint();
    shortcutEl.textContent = copy.shortcutCapture;
    updateSelectionBox();
    updateStitch();
  } else if (next === 'markup') {
    statusEl.textContent = markupTool === 'text' ? copy.markupTextHint : copy.markupHint;
    shortcutEl.textContent = copy.shortcutMarkup;
  } else if (next === 'redact') {
    statusEl.textContent = copy.redactHint;
    shortcutEl.textContent = '';
    if (!redactionEntered) {
      redactionEntered = true;
      for (const target of maskTargets) setMask(target, true, hiddenMask);
    }
  } else if (next === 'preview') {
    const pinned = floatCard.dataset.pinned === 'true';
    statusEl.textContent = pinned ? copy.previewPinnedHint : copy.previewHint;
    shortcutEl.textContent = copy.shortcutPreview;
  } else if (next === 'ocr') {
    statusEl.textContent = copy.ocrHint;
    shortcutEl.textContent = copy.shortcutOcr;
  } else if (next === 'recents') {
    statusEl.textContent = copy.recentsHint;
    shortcutEl.textContent = copy.shortcutRecents;
  }
}

function setCaptureMode(next) {
  drag = null;
  captureMode = next;
  finished = false;
  capturedHeight = 0;
  const scrolling = next === 'scroll';
  capStage.hidden = false;
  capStage.tabIndex = scrolling ? -1 : 0;
  scrollFrame.hidden = scrollPreview.hidden = scrollActions.hidden = !scrolling;
  scrollPreview.classList.remove('is-result');
  scrollFinish.disabled = true;
  scrollFinish.hidden = false;
  scrollReset.textContent = resetLabel;
  capToolbarWrap.hidden = scrolling;
  scrollStart.hidden = next !== 'region';
  capStage.dataset.mode = next;
  capStage.setAttribute('aria-label', scrolling ? copy.scrollLabel : next === 'window' ? copy.windowAria : copy.regionAria);
  for (const b of cmodeBtns) {
    b.setAttribute('aria-pressed', String(b.dataset.cmode === next));
  }
  updateSelectionBox();
  statusEl.textContent = captureHint();
  if (scrolling) {
    scrollFrame.scrollTop = 0;
    updateStitch();
    scrollFrame.focus({ preventScroll: true });
  }
}

function confirmCapture() {
  statusEl.textContent = copy.copiedHint;
  if (!reducedMotion.matches) {
    capFlash.animate(
      [{ opacity: 0 }, { opacity: 0.72, offset: 0.18 }, { opacity: 0 }],
      { duration: 300, easing: 'cubic-bezier(.22,.8,.3,1)' },
    );
  }
}

// Tab switching from toolbar icons and feature cards
for (const tab of tabs) {
  tab.addEventListener('click', () => setStep(tab.dataset.step));
}
for (const btn of cmodeBtns) {
  btn.addEventListener('click', () => setCaptureMode(btn.dataset.cmode));
}
for (const jumper of document.querySelectorAll('[data-jump]')) {
  jumper.addEventListener('click', (event) => {
    const featureLink = jumper.matches('a');
    if (featureLink && (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey)) return;
    if (featureLink) event.preventDefault();
    event.stopPropagation();
    if (jumper.dataset.markupTool) setMarkupTool(jumper.dataset.markupTool);
    setStep(jumper.dataset.jump);
    if (featureLink) {
      document.getElementById('workbench').scrollIntoView({
        behavior: reducedMotion.matches ? 'auto' : 'smooth',
        block: 'nearest',
      });
    }
  });
}

// Interactive drag-to-select on Panel 01
const clamp = (value, min, max) => Math.min(max, Math.max(min, value));
function moveSelection(s, dx, dy) {
  return { ...s, x: clamp(s.x + dx, 0, 1 - s.w), y: clamp(s.y + dy, 0, 1 - s.h) };
}

function resizeSelection(s, edge, dx, dy) {
  const left = edge.includes('w') ? clamp(s.x + dx, 0, s.x + s.w - 0.1) : s.x;
  const top = edge.includes('n') ? clamp(s.y + dy, 0, s.y + s.h - 0.1) : s.y;
  const right = edge.includes('e') ? clamp(s.x + s.w + dx, left + 0.1, 1) : s.x + s.w;
  const bottom = edge.includes('s') ? clamp(s.y + s.h + dy, top + 0.1, 1) : s.y + s.h;
  return { x: left, y: top, w: right - left, h: bottom - top };
}

capStage.addEventListener('pointerdown', (event) => {
  if (event.target.closest('.cap-toolbar-wrap')) return;
  if (captureMode !== 'region' || !event.isPrimary || event.button !== 0) return;
  const rect = capStage.getBoundingClientRect();
  drag = {
    id: event.pointerId, rect, initial: selection,
    action: event.target.dataset.edge || (capBox.contains(event.target) ? 'move' : 'draw'),
    sx: clamp((event.clientX - rect.left) / rect.width, 0, 1),
    sy: clamp((event.clientY - rect.top) / rect.height, 0, 1),
  };
  capStage.focus({ preventScroll: true });
  capStage.setPointerCapture(event.pointerId);
});

capStage.addEventListener('pointermove', (event) => {
  if (!drag || event.pointerId !== drag.id) return;
  const { initial, action, sx, sy, rect } = drag;
  const x = clamp((event.clientX - rect.left) / rect.width, 0, 1);
  const y = clamp((event.clientY - rect.top) / rect.height, 0, 1);
  if (action === 'move') {
    selection = moveSelection(initial, x - sx, y - sy);
  } else if (action === 'draw') {
    const w = Math.abs(x - sx);
    const h = Math.abs(y - sy);
    if (w < 0.1 || h < 0.1) return;
    selection = { x: Math.min(x, sx), y: Math.min(y, sy), w, h };
  } else {
    selection = resizeSelection(initial, action, x - sx, y - sy);
  }
  updateSelectionBox();
});

function stopDrag(event) {
  if (!drag || event.pointerId !== drag.id) return;
  drag = null;
}
capStage.addEventListener('pointerup', stopDrag);
capStage.addEventListener('pointercancel', stopDrag);
capStage.addEventListener('lostpointercapture', stopDrag);

capStage.addEventListener('keydown', (event) => {
  if (activeStep !== 'capture' || event.target.closest('button')) return;
  if (captureMode === 'region' && ['ArrowLeft', 'ArrowRight', 'ArrowUp', 'ArrowDown'].includes(event.key)) {
    event.preventDefault();
    const dx = (Number(event.key === 'ArrowRight') - Number(event.key === 'ArrowLeft')) / 128;
    const dy = (Number(event.key === 'ArrowDown') - Number(event.key === 'ArrowUp')) / 72;
    selection = event.shiftKey ? resizeSelection(selection, 'se', dx, dy) : moveSelection(selection, dx, dy);
    updateSelectionBox();
    return;
  }
  if (event.key === 'Enter') {
    event.preventDefault();
    if (captureMode === 'scroll') finishScroll();
    else confirmCapture();
  } else if (event.key === 'Escape') {
    event.preventDefault();
    if (captureMode === 'scroll') scrollReset.click();
    else capReset.click();
  }
});

capConfirm.addEventListener('click', (event) => {
  event.stopPropagation();
  confirmCapture();
});
capReset.addEventListener('click', (event) => {
  event.stopPropagation();
  selection = { ...defaultSel };
  setCaptureMode(captureMode);
});

// Panel 02: Live markup shape & text style preview
markupToolShape?.addEventListener('click', () => setMarkupTool('shape'));
markupToolText?.addEventListener('click', () => setMarkupTool('text'));

const textFonts = [
  { id: 'system', label: copy.systemFont || 'System Font' },
  { id: 'mono', label: 'SF Mono' },
  { id: 'serif', label: 'Georgia' },
];
let textFontIndex = 0;
markupFontBtn?.addEventListener('click', () => {
  textFontIndex = (textFontIndex + 1) % textFonts.length;
  const font = textFonts[textFontIndex];
  markupFontBtn.textContent = `${font.label} ▾`;
  if (markupText) markupText.dataset.font = font.id;
});
for (const sb of textSizeBtns) {
  sb.addEventListener('click', () => {
    for (const b of textSizeBtns) b.setAttribute('aria-pressed', String(b === sb));
    if (markupText) markupText.style.fontSize = `${sb.dataset.textSize}px`;
  });
}
for (const sw of textSwatchBtns) {
  sw.addEventListener('click', () => {
    for (const b of textSwatchBtns) b.setAttribute('aria-pressed', String(b === sw));
    if (markupText) markupText.style.color = sw.dataset.textColor;
  });
}
for (const sw of swatchBtns) {
  sw.addEventListener('click', () => {
    for (const b of swatchBtns) b.setAttribute('aria-pressed', String(b === sw));
    markupRect.setAttribute('stroke', sw.dataset.color);
  });
}
for (const wb of widthBtns) {
  wb.addEventListener('click', () => {
    for (const b of widthBtns) b.setAttribute('aria-pressed', String(b === wb));
    markupRect.setAttribute('stroke-width', wb.dataset.width);
  });
}

// Panel 03: Match the native 180 ms wipe and reverse wipe.
function setMask(target, covered, startClip) {
  const mask = target.querySelector('.redaction-mask');
  const from = startClip ?? getComputedStyle(mask).clipPath;
  for (const animation of mask.getAnimations()) animation.cancel();
  target.setAttribute('aria-pressed', String(covered));
  if (reducedMotion.matches) return;

  mask.animate([{ clipPath: from }, { clipPath: covered ? visibleMask : hiddenMask }], {
    duration: 180,
    easing: covered ? 'cubic-bezier(.333, 1, .667, 1)' : 'cubic-bezier(.333, 0, .667, 0)',
  });
}

for (const style of maskStyles) {
  style.addEventListener('click', () => {
    redactionDemo.dataset.redactionStyle = style.dataset.maskStyle;
    for (const button of maskStyles) {
      button.setAttribute('aria-pressed', String(button === style));
    }
  });
}
for (const target of maskTargets) {
  target.addEventListener('click', () => {
    setMask(target, target.getAttribute('aria-pressed') !== 'true');
  });
}

// Panel 04: Pin & Copy feedback
pinBtn.addEventListener('click', () => {
  const nextPinned = floatCard.dataset.pinned !== 'true';
  floatCard.dataset.pinned = String(nextPinned);
  pinBtn.setAttribute('aria-pressed', String(nextPinned));
  statusEl.textContent = nextPinned ? copy.previewPinnedHint : copy.previewHint;
});

async function svgSamplePNG(sampleId) {
  const sample = document.getElementById(sampleId);
  const svg = new XMLSerializer().serializeToString(sample);
  const image = new Image();
  image.src = 'data:image/svg+xml,' + encodeURIComponent(svg);
  await image.decode();

  const { width, height } = sample.viewBox.baseVal;
  const canvas = document.createElement('canvas');
  canvas.width = width * 3;
  canvas.height = height * 3;
  const context = canvas.getContext('2d');
  context.fillStyle = '#fff';
  context.fillRect(0, 0, canvas.width, canvas.height);
  context.drawImage(image, 0, 0, canvas.width, canvas.height);
  return new Promise((resolve, reject) => {
    canvas.toBlob((blob) => {
      if (blob) resolve(blob);
      else reject(new Error('Could not render the preview'));
    }, 'image/png');
  });
}

function bindCopy(button, label, write) {
  let timer;
  button.addEventListener('click', async () => {
    const step = activeStep;
    clearTimeout(timer);
    let feedback;
    try {
      await write();
      feedback = copy.copied;
    } catch {
      feedback = copy.copyFailed;
    }
    button.textContent = feedback;
    if (activeStep === step) statusEl.textContent = feedback;
    clearTimeout(timer);
    timer = setTimeout(() => { button.textContent = label; }, 1600);
  });
}

bindCopy(previewCopyBtn, copy.previewCopy, () => {
  // Keep the write inside the click gesture while the PNG is generated.
  return navigator.clipboard.write([new ClipboardItem({ 'image/png': svgSamplePNG('preview-sample') })]);
});
bindCopy(ocrCopyBtn, copy.copyAll, () => navigator.clipboard.writeText(
  document.getElementById('ocr-sample').textContent.trim(),
));
for (const btn of recentCopyBtns) {
  bindCopy(btn, copy.previewCopy, () => (
    navigator.clipboard.write([new ClipboardItem({ 'image/png': svgSamplePNG(btn.dataset.recentSample) })])
  ));
}

// Initialize
setMarkupTool('text');
setStep('capture');
