const copy = JSON.parse(document.getElementById('demo-copy').textContent);
const reducedMotion = matchMedia('(prefers-reduced-motion: reduce)');

const cmodeBtns = [...document.querySelectorAll('.cmode-btn')];
const tabs = [...document.querySelectorAll('.wb-tab')];
const panels = [...document.querySelectorAll('.wb-panel')];
const statusEl = document.getElementById('wb-status');
const editStatus = document.getElementById('edit-status');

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

const previewCopyBtn = document.getElementById('preview-copy-btn');

// Panel 05: OCR elements
const ocrCopyBtn = document.getElementById('ocr-copy-btn');

// Panel 06: Recents elements
const recentCopyBtns = [...document.querySelectorAll('.recent-copy-btn')];

const defaultSel = { x: 0.11, y: 0.22, w: 0.79, h: 0.57 };
const primaryWindow = document.getElementById('front-window');
let selectedWindow = primaryWindow;

function windowBounds() {
  if (!selectedWindow?.offsetWidth) selectedWindow = primaryWindow;
  if (!selectedWindow?.offsetWidth) return { x: 0.04, y: 0.08, w: 0.92, h: 0.84 };
  return {
    x: selectedWindow.offsetLeft / capStage.clientWidth,
    y: selectedWindow.offsetTop / capStage.clientHeight,
    w: selectedWindow.offsetWidth / capStage.clientWidth,
    h: selectedWindow.offsetHeight / capStage.clientHeight,
  };
}
for (const win of document.querySelectorAll('.cap-window')) {
  win.addEventListener('click', () => {
    if (captureMode !== 'window') return;
    selectedWindow = win;
    updateSelectionBox();
  });
}
if (typeof ResizeObserver !== 'undefined') {
  new ResizeObserver(() => {
    if (captureMode === 'window') updateSelectionBox();
  }).observe(capStage);
}

let activeStep = 'markup';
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
  document.getElementById('scroll-step').hidden = true;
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
  const s = captureMode === 'window' ? windowBounds() : selection;
  capStage.dataset.back = String(captureMode === 'window' && selectedWindow !== primaryWindow);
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
  markupTool = next === 'ellipse' ? 'shape' : next;
  if (next === 'arrow' || next === 'line') ink.arrow = next === 'arrow';
  const ellipseTool = document.getElementById('markup-ellipse');
  ellipseTool.setAttribute?.('aria-pressed', String(next === 'ellipse'));
  ellipseTool.classList?.toggle('snp-btn-active', next === 'ellipse');
  if (markupTool === 'shape') {
    const ellipse = next === 'ellipse';
    markupRect.setAttribute('rx', ellipse ? '99' : '4');
    markupRect.setAttribute('ry', ellipse ? String(Number(markupRect.getAttribute('height')) / 2) : '4');
  }
  if (markupDemo) markupDemo.dataset.markupTool = markupTool;
  if (markupToolText) {
    markupToolText.setAttribute?.('aria-pressed', String(markupTool === 'text'));
    markupToolText.classList?.toggle('snp-btn-active', markupTool === 'text');
  }
  if (markupToolShape) {
    markupToolShape.setAttribute?.('aria-pressed', String(next === 'shape'));
    markupToolShape.classList?.toggle('snp-btn-active', next === 'shape');
  }
  if (markupTextStrip) markupTextStrip.hidden = markupTool !== 'text';
  if (markupShapeStrip) markupShapeStrip.hidden = markupTool === 'text';
  drawInk();
  if (activeStep === 'markup') {
    editStatus.textContent = markupTool === 'text' ? copy.markupTextHint : copy.markupHint;
  }
}

function setStep(next) {
  activeStep = next;
  for (const tab of tabs) tab.setAttribute('aria-pressed', String(tab.dataset.step === next));
  for (const panel of panels) panel.hidden = panel.dataset.panel !== next;
  for (const link of document.querySelectorAll('[data-guide]')) link.hidden = link.dataset.guide !== next;
  if (next === 'markup') {
    editStatus.textContent = markupTool === 'text' ? copy.markupTextHint : copy.markupHint;
  } else if (next === 'redact') {
    editStatus.textContent = copy.redactHint;
    if (!redactionEntered) {
      redactionEntered = true;
      for (const target of maskTargets) setMask(target, true, hiddenMask);
    }
  } else {
    editStatus.textContent = next === 'translate' ? copy.compareHint : copy.ocrHint;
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
  document.getElementById('scroll-step').hidden = false;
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

document.getElementById('scroll-step').addEventListener('click', () => {
  scrollFrame.scrollBy({ top: scrollFrame.clientHeight * .75, behavior: reducedMotion.matches ? 'auto' : 'smooth' });
});
document.getElementById('markup-ellipse').addEventListener('click', () => setMarkupTool('ellipse'));
for (const button of document.querySelectorAll('.examples button')) {
  button.addEventListener('click', () => {
    search.value = button.textContent;
    filterRecents();
    search.focus();
  });
}
for (const tab of tabs) {
  tab.addEventListener('click', () => setStep(tab.dataset.step));
}
for (const btn of cmodeBtns) {
  btn.addEventListener('click', () => setCaptureMode(btn.dataset.cmode));
}
for (const jumper of document.querySelectorAll('[data-jump]')) {
  jumper.addEventListener('click', (event) => {
    event.stopPropagation();
    const next = jumper.dataset.jump;
    if (jumper.dataset.markupTool) {
      rememberMarkup();
      setMarkupTool(jumper.dataset.markupTool);
    }
    if (next !== 'preview') {
      setStep(next);
      tabs.find(tab => tab.dataset.step === next)?.focus({ preventScroll: true });
    } else {
      previewCopyBtn.focus({ preventScroll: true });
    }
    document.getElementById(next === 'preview' ? 'preview' : 'tools').scrollIntoView({
      behavior: reducedMotion.matches ? 'auto' : 'smooth', block: 'center',
    });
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
  if (event.target.closest('button')) return;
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

// The demo edits one shape, one line and one freehand sample in SVG coordinates.
const drawing = document.getElementById('drawing');
const chart = drawing.ownerSVGElement;
const tools = [...document.querySelectorAll('#markup-demo [data-tool]')];
const line = drawing.querySelector?.('[data-ink="arrow"]');
const pen = drawing.querySelector?.('[data-ink="pen"]');
const handles = document.getElementById('handles');
let ink = {
  arrow: true,
  ends: [[285, 94], [378, 39]],
  stroke: [[64, 100], [86, 92], [97, 100], [125, 94], [158, 97]],
};

function selectedStroke() {
  if (markupTool === 'pen') return pen;
  return markupTool === 'arrow' || markupTool === 'line' ? line : markupRect;
}

function strokeBounds(points) {
  let left = 600, top = 172, right = 0, bottom = 0;
  for (const [x,y] of points) {
    left = Math.min(left,x);
    top = Math.min(top,y);
    right = Math.max(right,x);
    bottom = Math.max(bottom,y);
  }
  return [[left,top],[right,bottom]];
}

function drawInk() {
  if (!chart) return;
  const [[x, y], [u, v]] = ink.ends;
  const angle = Math.atan2(v - y, u - x);
  const wing = a => [u - 15 * Math.cos(a), v - 15 * Math.sin(a)];
  const tip = ink.arrow ? ' M' + wing(angle - .5) + ' L' + [u,v] + ' L' + wing(angle + .5) : '';
  line.setAttribute('d', 'M' + [x,y] + ' L' + [u,v] + tip);
  pen.setAttribute('d', 'M' + ink.stroke.join(' L'));
  const box = ['x','y','width','height'].map(key => Number(markupRect.getAttribute(key)));
  const [left, top, width, height] = box;
  let ends = ink.ends;
  if (markupTool === 'shape') ends = [[left, top], [left + width, top + height]];
  if (markupTool === 'pen') ends = strokeBounds(ink.stroke);
  handles.style.display = markupTool === 'text' ? 'none' : '';
  [...handles.children].forEach((node, index) => {
    node.setAttribute('cx', ends[index][0]);
    node.setAttribute('cy', ends[index][1]);
  });
  for (const button of tools) {
    const active = button.dataset.tool === markupTool && !(markupTool === 'shape' && markupRect.getAttribute('rx') === '99');
    button.setAttribute('aria-pressed', String(active));
    button.classList.toggle('snp-btn-active', active);
  }
  const current = selectedStroke();
  for (const button of swatchBtns) button.setAttribute('aria-pressed', String(button.dataset.color === current.getAttribute('stroke')));
  for (const button of widthBtns) button.setAttribute('aria-pressed', String(button.dataset.width === current.getAttribute('stroke-width')));
  syncAnnotation();
}

function initDrawing() {
  for (const button of tools.filter(b => ['pen','line','arrow'].includes(b.dataset.tool))) {
    button.addEventListener('click', () => setMarkupTool(button.dataset.tool));
  }
  markupText.addEventListener('focusin', () => setMarkupTool('text'));
  const point = event => {
    const p = new DOMPoint(event.clientX, event.clientY).matrixTransform(chart.getScreenCTM().inverse());
    return [clamp(Math.round(p.x), 6, 594), clamp(Math.round(p.y), 6, 166)];
  };
  let gesture;
  chart.addEventListener('pointerdown', event => {
    if (gesture || event.button !== 0) return;
    const node = event.target;
    const handle = node.dataset.handle;
    if (node === markupRect) setMarkupTool(node.getAttribute('rx') === '99' ? 'ellipse' : 'shape');
    else if (node === line) setMarkupTool(ink.arrow ? 'arrow' : 'line');
    else if (node === pen) setMarkupTool('pen');
    else if (!handle && markupTool !== 'pen') return;
    const origin = point(event);
    const bounds = ['x','y','width','height'].map(k => Number(markupRect.getAttribute(k)));
    gesture = { id: event.pointerId, origin, handle, bounds, prev: ink, free: markupTool === 'pen' && !handle && node !== pen };
    chart.setPointerCapture(event.pointerId);
    event.preventDefault();
  });
  chart.addEventListener('pointermove', event => {
    if (gesture?.id !== event.pointerId) return;
    const {origin, handle, bounds, prev, free} = gesture;
    const [x,y] = point(event);
    const dx = x - origin[0], dy = y - origin[1];
    if (!gesture.moved) {
      if (Math.abs(dx) + Math.abs(dy) < 2) return;
      rememberMarkup();
      ink = structuredClone(prev);
      gesture.moved = true;
      if (free) ink.stroke = [origin];
    }
    if (free) {
      ink.stroke.push([x,y]);
    } else if (markupTool === 'shape') {
      const [l,t,w,h] = bounds;
      const a = handle === 'start' ? [Math.min(x,l+w-12),Math.min(y,t+h-12)] : [l,t];
      const b = handle === 'end' ? [Math.max(x,l+12),Math.max(y,t+12)] : [l+w,t+h];
      markupRect.setAttribute('x', handle ? a[0] : clamp(l+dx,6,594-w));
      markupRect.setAttribute('y', handle ? a[1] : clamp(t+dy,6,166-h));
      markupRect.setAttribute('width', b[0]-a[0]);
      markupRect.setAttribute('height', b[1]-a[1]);
      if (markupRect.getAttribute('rx') === '99') markupRect.setAttribute('ry', (b[1]-a[1])/2);
    } else if (handle && markupTool === 'pen') {
      const [[l,t],[r,b]] = strokeBounds(prev.stroke);
      const [ox,oy] = handle === 'start' ? [r,b] : [l,t];
      const sx = (x-ox) / ((handle === 'start' ? l-r : r-l) || 1);
      const sy = (y-oy) / ((handle === 'start' ? t-b : b-t) || 1);
      ink.stroke = prev.stroke.map(([a,c]) => [ox+(a-ox)*sx, oy+(c-oy)*sy]);
    } else if (handle) {
      ink.ends[handle === 'start' ? 0 : 1] = [x,y];
    } else {
      const key = markupTool === 'pen' ? 'stroke' : 'ends';
      const pts = prev[key];
      const [[l,t],[r,b]] = strokeBounds(pts);
      const tx = clamp(dx, 6-l, 594-r);
      const ty = clamp(dy, 6-t, 166-b);
      ink[key] = pts.map(([a,b]) => [a+tx,b+ty]);
    }
    drawInk();
  });
  chart.addEventListener('lostpointercapture', event => {
    if (gesture?.id === event.pointerId) gesture = null;
  });
  setMarkupTool('arrow');
}

// Keep the same annotation in the live preview and in subsequent pins.
function syncAnnotation() {
  const shape = document.getElementById('preview-sample').querySelector?.('rect');
  if (!shape) return;
  for (const key of ['x','y','width','height','rx','ry']) shape.setAttribute(key, markupRect.getAttribute(key));
  const preview = document.getElementById('preview-sample');
  for (const stroke of [line, pen]) {
    const path = preview.querySelector('[data-ink="' + stroke.dataset.ink + '"]');
    for (const key of ['d','stroke','stroke-width']) path.setAttribute(key, stroke.getAttribute(key));
  }
  shape.setAttribute('stroke', markupRect.getAttribute('stroke'));
  shape.setAttribute('stroke-width', markupRect.getAttribute('stroke-width'));
}


// Undo styling and geometry within the demo only. Native text editing keeps
// its own undo stack when the editable annotation has focus.
const undoButton = document.getElementById('markup-undo');
const undoStack = [];
function rememberMarkup() {
  const attributes = ['x', 'y', 'width', 'height', 'rx', 'ry', 'stroke', 'stroke-width'];
  const shape = attributes.map(name => markupRect.getAttribute(name));
  const pressed = [...textSizeBtns, ...textSwatchBtns].filter(
    button => button.getAttribute('aria-pressed') === 'true',
  );
  const tool = markupTool === 'shape' && shape[4] === '99' ? 'ellipse' : markupTool;
  const savedInk = structuredClone(ink);
  const styles = [line, pen].map(node => [node.getAttribute('stroke'), node.getAttribute('stroke-width')]);
  const font = textFontIndex;
  const style = markupText.style.cssText;
  undoStack.push(() => {
    ink = savedInk;
    [line, pen].forEach((node,i) => {
      node.setAttribute('stroke', styles[i][0]);
      node.setAttribute('stroke-width', styles[i][1]);
    });
    setMarkupTool(tool);
    attributes.forEach((name, i) => markupRect.setAttribute(name, shape[i]));
    for (const button of [...textSizeBtns, ...textSwatchBtns]) {
      button.setAttribute('aria-pressed', String(pressed.includes(button)));
    }
    textFontIndex = font;
    markupFontBtn.textContent = textFonts[font].label + ' ▾';
    markupText.dataset.font = textFonts[font].id;
    markupText.style.cssText = style;
    drawInk();
  });
  if (undoStack.length > 20) undoStack.shift();
  undoButton.disabled = false;
}
undoButton.addEventListener('click', () => {
  undoStack.pop()?.();
  undoButton.disabled = !undoStack.length;
});
markupDemo.addEventListener('keydown', event => {
  if (event.target.isContentEditable || event.shiftKey || !(event.metaKey || event.ctrlKey)) return;
  if (event.key.toLowerCase() === 'z' && undoStack.length) {
    event.preventDefault();
    undoButton.click();
  }
});
markupDemo.addEventListener('click', event => {
  const button = event.target.closest('[data-tool], #markup-ellipse, .snp-style-strip button');
  if (button && button.getAttribute('aria-pressed') !== 'true') rememberMarkup();
}, true);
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
    selectedStroke().setAttribute('stroke', sw.dataset.color);
    syncAnnotation();
  });
}
for (const wb of widthBtns) {
  wb.addEventListener('click', () => {
    for (const b of widthBtns) b.setAttribute('aria-pressed', String(b === wb));
    selectedStroke().setAttribute('stroke-width', wb.dataset.width);
    syncAnnotation();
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
    updateMaskButton();
  });
}

const maskAll = document.getElementById('mask-all');
function updateMaskButton() {
  const allCovered = Array.from(maskTargets).every(target => target.getAttribute('aria-pressed') === 'true');
  maskAll.textContent = allCovered ? copy.revealAll : copy.maskAll;
  return allCovered;
}
maskAll.addEventListener('click', () => {
  const covered = !updateMaskButton();
  for (const target of maskTargets) setMask(target, covered);
  updateMaskButton();
});

// Locate the corresponding line even after inline edits in the OCR result.
const outputText = document.getElementById('ocr-sample');
for (const line of document.querySelectorAll('[data-line]')) {
  line.addEventListener('click', () => {
    const lines = outputText.innerText.split('\n');
    const index = Number(line.dataset.line);
    outputText.focus();
    if (!lines[index]) return;
    const range = document.createRange();
    range.selectNodeContents(outputText);
    const node = outputText.firstChild;
    if (node?.nodeType === Node.TEXT_NODE && outputText.childNodes.length === 1) {
      const start = lines.slice(0, index).reduce((sum, text) => sum + text.length + 1, 0);
      range.setStart(node, start);
      range.setEnd(node, start + lines[index].length);
    }
    window.getSelection().removeAllRanges();
    window.getSelection().addRange(range);
  });
}

async function svgSamplePNG(sampleId) {
  let sample = typeof sampleId === 'string' ? document.getElementById(sampleId) : sampleId;
  const { width, height } = sample.viewBox.baseVal;
  const needsDefs = Boolean(sample.querySelector?.('use'));
  const needsDimensions = Boolean(sample.getAttribute && (!sample.getAttribute('width') || !sample.getAttribute('height')));
  // A standalone SVG cannot refer back to the page's shared artwork, and Firefox requires explicit dimensions.
  if (needsDefs || needsDimensions) {
    sample = sample.cloneNode(true);
    if (needsDimensions) {
      sample.setAttribute('width', String(width));
      sample.setAttribute('height', String(height));
    }
    if (needsDefs) {
      const defs = document.createElementNS('http://www.w3.org/2000/svg', 'defs');
      for (const id of ['arch-sky', 'arch-scene']) defs.append(document.getElementById(id).cloneNode(true));
      sample.prepend(defs);
    }
  }
  const svg = new XMLSerializer().serializeToString(sample);
  const image = new Image();
  image.src = 'data:image/svg+xml,' + encodeURIComponent(svg);
  await image.decode();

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
    clearTimeout(timer);
    let feedback;
    try {
      await write();
      feedback = copy.copied;
    } catch {
      feedback = copy.copyFailed;
    }
    button.textContent = feedback;

    clearTimeout(timer);
    timer = setTimeout(() => { button.textContent = label; }, 1600);
  });
}

bindCopy(previewCopyBtn, copy.previewCopy, () => {
  // Keep the write inside the click gesture while the PNG is generated.
  return navigator.clipboard.write([new ClipboardItem({ 'image/png': svgSamplePNG('preview-sample') })]);
});
bindCopy(ocrCopyBtn, copy.copyAll, () => navigator.clipboard.writeText(
  (document.getElementById('ocr-sample').innerText ?? document.getElementById('ocr-sample').textContent).trim(),
));
for (const btn of recentCopyBtns) {
  bindCopy(btn, copy.previewCopy, () => (
    navigator.clipboard.write([new ClipboardItem({ 'image/png': svgSamplePNG(btn.dataset.recentSample) })])
  ));
}

// Initialize
setMarkupTool('text');
const compare = document.getElementById('compare');
const original = document.getElementById('original');
const pairs = [...document.querySelectorAll('[data-pair]')];
function highlightPair(key) {
  for (const row of pairs) row.classList.toggle('paired', row.dataset.pair === key);
}
for (const row of pairs) {
  for (const type of ['pointerenter', 'focus', 'click']) {
    row.addEventListener(type, () => highlightPair(row.dataset.pair));
  }
  row.addEventListener('pointerleave', event => {
    if (event.pointerType === 'mouse') highlightPair(null);
  });
  row.addEventListener('blur', () => highlightPair(null));
}
compare.addEventListener('click', () => {
  original.hidden = !original.hidden;
  compare.setAttribute('aria-pressed', String(!original.hidden));
  highlightPair(null);
});
// All examples are bundled. Switching languages never contacts an AI service.
const targetLanguage = document.getElementById('target-language');
const translated = document.getElementById('translated');
let sample = copy;
if (targetLanguage.options) {
  for (const {lang, language} of copy.targets) {
    if (lang !== targetLanguage.value) targetLanguage.add(new Option(language, lang));
  }
}
targetLanguage.addEventListener('change', () => {
  sample = copy.targets.find(item => item.lang === targetLanguage.value);
  translated.lang = sample.lang;
  translated.children[0].textContent = sample.first;
  translated.children[1].textContent = sample.second;
  highlightPair(null);
});
bindCopy(document.getElementById('copy-translation'), copy.previewCopy,
  () => navigator.clipboard.writeText([sample.first, sample.second].join('\n\n')));

if (chart) initDrawing();
setStep('markup');
function openTranslation() {
  setStep('translate');
  document.getElementById('tools').scrollIntoView({ block: 'start' });
}
document.getElementById('try-translation')?.addEventListener('click', event => {
  event.preventDefault();
  openTranslation();
  document.getElementById('translate').focus({ preventScroll: true });
});
if (typeof location !== 'undefined' && location.hash === '#translate') openTranslation();
updateSelectionBox();
