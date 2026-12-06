const copy = JSON.parse(document.getElementById('demo-copy').textContent);
const demo = document.querySelector('.demo');
const stage = demo.querySelector('.stage');
const sample = demo.querySelector('.sample');
const art = demo.querySelector('.art');
const overlay = demo.querySelector('.selection');
const measure = demo.querySelector('.measure');
const flash = demo.querySelector('.capture-flash');
const reducedMotion = matchMedia('(prefers-reduced-motion: reduce)');
const ease = 'cubic-bezier(.22,.8,.3,1)';
const status = demo.querySelector('.status');
const action = demo.querySelector('.action');
const label = action.querySelector('.action-label');
const key = action.querySelector('.key');
const draft = demo.querySelector('.draft-preview');
const modes = [...demo.querySelectorAll('.mode')];
const defaultRegion = { x: .17, y: .24, width: .65, height: .62 };
const wholeWindow = { x: 0, y: 0, width: 1, height: 1 };
let selection = defaultRegion;
let mode = 'region';
let step = 'capture';
let drag = null;
let capture = null;
let selectionMotion = null;
let transfer = null;

function animateFeedback(element, keyframes, duration) {
  if (reducedMotion.matches) return;
  for (const animation of element.getAnimations()) animation.cancel();
  element.animate(keyframes, { duration, easing: ease });
}

function cancelTransfer() {
  transfer?.animation.cancel();
  transfer?.image.remove();
  transfer = null;
  stage.classList.remove('is-transferring');
}

function shiftSelection(previous) {
  const current = { left: overlay.style.left, top: overlay.style.top, width: overlay.style.width, height: overlay.style.height };
  selectionMotion?.cancel();
  if (reducedMotion.matches || !previous) return;
  selectionMotion = overlay.animate([previous, current], { duration: 260, easing: ease });
}

function drawSelection() {
  overlay.style.left = `${selection.x * 100}%`;
  overlay.style.top = `${selection.y * 100}%`;
  overlay.style.width = `${selection.width * 100}%`;
  overlay.style.height = `${selection.height * 100}%`;
  const width = Math.round(sample.clientWidth * selection.width);
  const height = Math.round(sample.clientHeight * selection.height);
  measure.textContent = `${width} × ${height}`;
  overlay.classList.toggle('is-small', width < 80 || height < 30);
}

function setStep(next, message) {
  const labels = {
    capture: [copy.copy, '↵'],
    copied: [copy.paste, '⌘V'],
    pasted: [copy.retry, ''],
  };
  step = next;
  stage.dataset.step = next;
  draft.parentElement.setAttribute('aria-hidden', String(next !== 'pasted'));
  action.dataset.step = next;
  label.textContent = labels[next][0];
  key.textContent = labels[next][1];
  key.hidden = !key.textContent;
  if (next === 'copied') action.setAttribute('aria-keyshortcuts', 'Meta+V Control+V');
  else action.removeAttribute('aria-keyshortcuts');
  status.textContent = message;
  if (next !== 'capture') {
    animateFeedback(label, [{ opacity: .4, transform: 'translateY(3px)' }, { opacity: 1, transform: 'none' }], 190);
  }
}

function setMode(next) {
  const previous = selectionMotion?.playState === 'running'
    ? getComputedStyle(overlay)
    : overlay.style;
  const previousBounds = { left: previous.left, top: previous.top, width: previous.width, height: previous.height };
  cancelTransfer();
  selectionMotion?.cancel();
  mode = next;
  stage.dataset.mode = next;
  sample.setAttribute('aria-label', next === 'window'
    ? copy.windowLabel
    : copy.sampleLabel);
  for (const button of modes) {
    button.setAttribute('aria-pressed', String(button.dataset.mode === next));
  }
  selection = next === 'window' ? wholeWindow : defaultRegion;
  capture = null;
  draft.replaceChildren();
  drawSelection();
  setStep('capture', mode === 'window' ? copy.windowSelected : copy.dragPrompt);
  shiftSelection(previousBounds);
}

function copySelection() {
  if (!art.complete || !art.naturalWidth) {
    status.textContent = copy.loading;
    return;
  }
  selectionMotion?.cancel();
  const frame = document.createElement('canvas');
  frame.width = sample.clientWidth;
  frame.height = sample.clientHeight;
  const context = frame.getContext('2d');
  const barHeight = art.offsetTop;
  context.fillStyle = '#262238';
  context.fillRect(0, 0, frame.width, barHeight);
  for (const [i, color] of ['#f6a29a', '#f6cd91', '#9bd3aa'].entries()) {
    context.beginPath();
    context.fillStyle = color;
    context.arc(13 + i * 10, barHeight / 2, 3, 0, Math.PI * 2);
    context.fill();
  }
  context.font = '10px system-ui';
  context.textBaseline = 'middle';
  context.fillStyle = '#e4dce8';
  context.fillText(copy.coastline, 48, barHeight / 2);

  const scale = Math.max(frame.width / art.naturalWidth, art.clientHeight / art.naturalHeight);
  const sourceWidth = frame.width / scale;
  const sourceHeight = art.clientHeight / scale;
  context.drawImage(
    art,
    (art.naturalWidth - sourceWidth) / 2,
    (art.naturalHeight - sourceHeight) * .47,
    sourceWidth, sourceHeight, 0, barHeight, frame.width, art.clientHeight,
  );

  const width = Math.max(1, Math.round(frame.width * selection.width));
  const height = Math.max(1, Math.round(frame.height * selection.height));
  capture = document.createElement('canvas');
  capture.width = width;
  capture.height = height;
  capture.setAttribute('role', 'img');
  capture.setAttribute('aria-label', copy.pastedAlt);
  capture.getContext('2d').drawImage(
    frame, Math.round(frame.width * selection.x), Math.round(frame.height * selection.y),
    width, height, 0, 0, width, height,
  );
  setStep('copied', copy.copied);
  animateFeedback(flash, [{ opacity: 0 }, { opacity: .76, offset: .15 }, { opacity: 0 }], 330);
}

function pasteSelection() {
  draft.replaceChildren(capture);
  setStep('pasted', copy.pasted);
  if (reducedMotion.matches) return;

  stage.classList.add('is-transferring');
  const source = overlay.getBoundingClientRect();
  const target = draft.getBoundingClientRect();
  const bounds = stage.getBoundingClientRect();
  const scale = Math.min(target.width / capture.width, target.height / capture.height);
  const targetWidth = capture.width * scale;
  const targetHeight = capture.height * scale;
  const image = document.createElement('canvas');
  image.width = capture.width;
  image.height = capture.height;
  image.getContext('2d').drawImage(capture, 0, 0);
  image.className = 'transfer';
  image.setAttribute('aria-hidden', 'true');
  image.style.left = `${source.left - bounds.left - stage.clientLeft}px`;
  image.style.top = `${source.top - bounds.top - stage.clientTop}px`;
  image.style.width = `${source.width}px`;
  image.style.height = `${source.height}px`;
  stage.append(image);

  const x = target.left - source.left + (target.width - targetWidth) / 2;
  const y = target.top - source.top + (target.height - targetHeight) / 2;
  const end = `translate(${x}px, ${y}px) scale(${targetWidth / source.width}, ${targetHeight / source.height})`;
  const animation = image.animate([
    { opacity: .25, transform: 'none' },
    { opacity: 1, offset: .16 },
    { opacity: 1, transform: end },
  ], { duration: 420, easing: ease });
  transfer = { image, animation };
  animation.onfinish = () => {
    cancelTransfer();
    animateFeedback(draft, [{ boxShadow: '0 0 0 3px #b49ded' }, { boxShadow: '0 0 0 0 #b49ded00' }], 230);
  };
}

function advance() {
  if (step === 'capture') copySelection();
  else if (step === 'copied') pasteSelection();
  else setMode(mode);
}

function position(event, bounds) {
  return {
    x: Math.min(1, Math.max(0, (event.clientX - bounds.left) / bounds.width)),
    y: Math.min(1, Math.max(0, (event.clientY - bounds.top) / bounds.height)),
  };
}

for (const button of modes) {
  button.addEventListener('click', () => setMode(button.dataset.mode));
}
action.addEventListener('click', advance);

sample.addEventListener('pointerdown', (event) => {
  if (mode !== 'region' || drag || !event.isPrimary || event.button !== 0) return;
  selectionMotion?.cancel();
  const bounds = sample.getBoundingClientRect();
  drag = { id: event.pointerId, bounds, start: position(event, bounds), moved: false };
  sample.focus({ preventScroll: true });
  try {
    sample.setPointerCapture(event.pointerId);
  } catch {
    // A pointer can end before the browser grants capture.
  }
});
sample.addEventListener('pointermove', (event) => {
  if (event.pointerId !== drag?.id) return;
  const end = position(event, drag.bounds);
  const width = Math.abs(end.x - drag.start.x);
  const height = Math.abs(end.y - drag.start.y);
  if (width * drag.bounds.width < 6 || height * drag.bounds.height < 6) return;
  if (!drag.moved) {
    drag.moved = true;
    cancelTransfer();
    sample.classList.add('is-dragging');
    capture = null;
    draft.replaceChildren();
    setStep('capture', copy.releasing);
  }
  selection = { x: Math.min(drag.start.x, end.x), y: Math.min(drag.start.y, end.y), width, height };
  drawSelection();
});
function endDrag(event) {
  if (event.pointerId !== drag?.id) return;
  sample.classList.remove('is-dragging');
  if (drag.moved) setStep('capture', copy.selected);
  drag = null;
}
sample.addEventListener('pointerup', endDrag);
sample.addEventListener('pointercancel', endDrag);
sample.addEventListener('lostpointercapture', endDrag);

demo.addEventListener('keydown', (event) => {
  if (event.key === 'Escape') {
    event.preventDefault();
    setMode(mode);
  } else if (event.target === sample && event.key === 'Enter' && step === 'capture') {
    event.preventDefault();
    copySelection();
  } else if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'v' && step === 'copied') {
    event.preventDefault();
    pasteSelection();
  }
});
reducedMotion.addEventListener('change', (event) => {
  if (!event.matches) return;
  cancelTransfer();
  for (const animation of demo.getAnimations({ subtree: true })) animation.cancel();
});
new ResizeObserver(() => {
  cancelTransfer();
  drawSelection();
}).observe(sample);
const intro = new IntersectionObserver(([entry]) => {
  if (!entry.isIntersecting) return;
  stage.classList.add('is-introduced');
  intro.disconnect();
}, { threshold: .2 });
intro.observe(stage);
drawSelection();
