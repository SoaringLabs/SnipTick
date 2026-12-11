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
    const rightPct = Math.min(44, Math.max(2, (1 - (s.x + s.w)) * 100));
    capToolbarWrap.style.right = `${rightPct.toFixed(2)}%`;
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
  activeStep = next;
  for (const t of tabs) {
    t.setAttribute('aria-selected', String(t.dataset.step === next));
  }
  for (const p of panels) {
    p.hidden = p.dataset.panel !== next;
  }
  cmodeGroup.hidden = next !== 'capture';

  if (next === 'capture') {
    statusEl.textContent = captureMode === 'window' ? copy.windowHint : copy.captureHint;
    shortcutEl.textContent = copy.shortcutCapture;
    updateSelectionBox();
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
  captureMode = next;
  capStage.dataset.mode = next;
  capStage.setAttribute('aria-label', next === 'window' ? copy.windowAria : copy.regionAria);
  for (const b of cmodeBtns) {
    b.setAttribute('aria-pressed', String(b.dataset.cmode === next));
  }
  if (next === 'region') selection = { ...defaultSel };
  updateSelectionBox();
  statusEl.textContent = next === 'window' ? copy.windowHint : copy.captureHint;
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
capStage.addEventListener('pointerdown', (event) => {
  if (event.target.closest('.cap-toolbar-wrap')) return;
  if (captureMode !== 'region' || !event.isPrimary || event.button !== 0) return;
  const rect = capStage.getBoundingClientRect();
  drag = {
    id: event.pointerId,
    rect,
    sx: Math.min(1, Math.max(0, (event.clientX - rect.left) / rect.width)),
    sy: Math.min(1, Math.max(0, (event.clientY - rect.top) / rect.height)),
  };
  capStage.focus({ preventScroll: true });
  try { capStage.setPointerCapture(event.pointerId); } catch {}
});

capStage.addEventListener('pointermove', (event) => {
  if (!drag || event.pointerId !== drag.id) return;
  const x = Math.min(1, Math.max(0, (event.clientX - drag.rect.left) / drag.rect.width));
  const y = Math.min(1, Math.max(0, (event.clientY - drag.rect.top) / drag.rect.height));
  const w = Math.abs(x - drag.sx);
  const h = Math.abs(y - drag.sy);
  if (w < 0.06 || h < 0.08) return;
  selection = { x: Math.min(x, drag.sx), y: Math.min(y, drag.sy), w, h };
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
  if (activeStep !== 'capture') return;
  if (event.key === 'Enter') {
    event.preventDefault();
    confirmCapture();
  } else if (event.key === 'Escape') {
    event.preventDefault();
    setCaptureMode(captureMode);
  }
});

capConfirm.addEventListener('click', (event) => {
  event.stopPropagation();
  confirmCapture();
});
capReset.addEventListener('click', (event) => {
  event.stopPropagation();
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
