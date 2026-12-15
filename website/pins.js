(() => {
  const $ = (id) => document.getElementById(id),
    desk = $('desk'),
    pins = $('pin-layer'),
    toggle = $('togglepins'),
    msg = $('pinmsg'),
    windows = new Map(),
    clamp = (x, max) => Math.max(0, Math.min(x, max));
  const pinIcon = $('pin-selection').firstElementChild;
  let z = 1;
  let lastWidth = desk.clientWidth;
  function refreshLayout() {
    if (pins.hidden || !desk.clientWidth || lastWidth === desk.clientWidth) return;
    lastWidth = desk.clientWidth;
    windows.forEach((el, k) => layout(k, el));
  }
  const tips = copy.movePins;
  const note = desk.querySelector('[contenteditable]');
  const initialNote = note.cloneNode(true);
  let msgTimer;
  function setMsg(text, temporary = false) {
    clearTimeout(msgTimer);
    msg.textContent = text;
    if (temporary) {
      msgTimer = setTimeout(() => {
        msg.textContent = !windows.size ? copy.resetDemo : pins.hidden ? copy.showPins : tips;
      }, 1600);
    }
  }
  function sync() {
    toggle.textContent = pins.hidden ? copy.showPins : copy.hidePins;
    toggle.disabled = !windows.size;
    document.querySelectorAll('[data-source]').forEach((b) => {
      const on = windows.has(b.dataset.source);
      b.ariaPressed = String(on);
      b.title = on ? copy.unpin : copy.pin;
      b.setAttribute('aria-label', b.title);
    });
    $('float-card').dataset.pinned = String(windows.has('graph'));
    if (!windows.size) {
      pins.hidden = false;
      toggle.textContent = copy.hidePins;
      setMsg(copy.resetDemo);
    }
  }
  function size() {
    return Math.min(
      desk.clientWidth <= 860 ? 207 : 315,
      desk.clientWidth * (desk.clientWidth <= 860 ? 0.49 : 0.304),
    );
  }
  // Constrain the complete window, including the action bar, to the demo.
  function place(el, x, y, w, snap = false) {
    el.style.width =
      Math.max(146, Math.min(w, desk.clientWidth - 12, (desk.clientHeight - 52) * 1.63)) + 'px';
    const a = el.offsetWidth,
      b = el.offsetHeight,
      X = desk.clientWidth - a,
      Y = desk.clientHeight - b;
    if (snap) {
      const xs = [9, X - 9],
        ys = [9, Y - 9];
      for (let o of windows.values())
        if (o !== el) {
          let l = o.offsetLeft,
            t = o.offsetTop,
            r = l + o.offsetWidth,
            d = t + o.offsetHeight;
          xs.push(l, r - a, l - a - 9, r + 9);
          ys.push(t, d - b, t - b - 9, d + 9);
        }
      x = xs.find((v) => Math.abs(v - x) < 8) ?? x;
      y = ys.find((v) => Math.abs(v - y) < 8) ?? y;
    }
    el.style.left = clamp(x, X) + 'px';
    el.style.top = clamp(y, Y) + 'px';
  }
  // Arrange references around the editable note, keeping the center readable.
  function layout(k, el) {
    const w = size(),
      W = desk.clientWidth,
      H = desk.clientHeight,
      m = W <= 860,
      idx = k === 'art' ? 0 : k === 'hall' ? 1 : k === 'graph' ? 2 : 3;
    place(el, 0, 0, w);
    const xs = [
      m ? 9 : W * 0.05,
      W - w - (m ? 9 : W * 0.05),
      Math.max(9, (W - w) / 2 - (m ? 14 : 36)),
      Math.min(W - w - 9, (W - w) / 2 + (m ? 14 : 36)),
    ];
    const ys = [
      m ? 10 : 44,
      H - el.offsetHeight - (m ? 10 : 44),
      H - el.offsetHeight - 10,
      m ? 18 : 24,
    ];
    place(el, xs[idx], ys[idx], w);
  }
  function drop(k) {
    windows.get(k)?.remove();
    windows.delete(k);
    pins.hidden = false;
    setMsg(tips);
    sync();
  }
  function zoom(el, w) {
    place(el, el.offsetLeft + (el.offsetWidth - w) / 2, el.offsetTop + (el.offsetWidth - w) * 0.27, w);
  }
  async function output(el, save) {
    try {
      const svg = el.querySelector('.pinpic svg, #preview-sample');
      if (save) {
        const link = document.createElement('a');
        link.href = URL.createObjectURL(await svgSamplePNG(svg));
        link.download = 'SnipTick.png';
        link.click();
        setTimeout(() => URL.revokeObjectURL(link.href), 3000);
      } else {
        await navigator.clipboard.write([new ClipboardItem({ 'image/png': svgSamplePNG(svg) })]);
        setMsg(copy.copied, true);
      }
    } catch {
      setMsg(copy.copyFailed, true);
    }
  }
  // Snapshot only the local demo artwork. Use the CSS layout boxes so the
  // crop follows both window selection and the stacked mobile illustration.
  function selectionImage() {
    const bounds = capBox.getBoundingClientRect();
    const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
    svg.setAttribute('viewBox', `0 0 ${Math.round(bounds.width)} ${Math.round(bounds.height)}`);
    function draw(tag, attributes, content) {
      const node = document.createElementNS(svg.namespaceURI, tag);
      for (const [key, value] of Object.entries(attributes)) node.setAttribute(key, value);
      if (content) node.textContent = content;
      svg.append(node);
      return node;
    }
    function box(element) {
      const rect = element.getBoundingClientRect();
      return { x: rect.left - bounds.left, y: rect.top - bounds.top, width: rect.width, height: rect.height };
    }
    draw('rect', { width: '100%', height: '100%', fill: '#e6e6e6' });
    const layers = [...capStage.querySelectorAll('.cap-window')];
    if (capStage.dataset.back === 'true') layers.reverse();
    for (const layer of layers) {
      if (!layer.offsetWidth) continue;
      draw('rect', { ...box(layer), fill: 'white', rx: 10 });
      draw('rect', { ...box(layer.querySelector('.win-bar')), fill: '#fafaf8' });
      const art = layer.querySelector('.arch-art');
      if (art) {
        const scene = draw('svg', {
          ...box(art),
          viewBox: '0 0 380 300',
          preserveAspectRatio: 'xMidYMid slice',
        });
        scene.append(art.querySelector('use').cloneNode(true));
      }
      const walker = document.createTreeWalker(layer, NodeFilter.SHOW_TEXT);
      const range = document.createRange();
      // Each range rectangle is a single line fragment of the sample text.
      while (walker.nextNode()) {
        const node = walker.currentNode;
        if (!node.textContent.trim()) continue;
        const style = getComputedStyle(node.parentElement);
        let line;
        for (let i = 0; i < node.length; i++) {
          range.setStart(node, i);
          range.setEnd(node, i + 1);
          const rect = range.getBoundingClientRect();
          if (!rect.height) continue;
          const y = Math.round(rect.top - bounds.top);
          if (line?.y !== y) {
            const text = draw('text', {
              x: rect.left - bounds.left,
              y: y + parseFloat(style.fontSize),
              fill: style.color,
              'font-size': style.fontSize,
              'font-family': 'system-ui',
              'font-weight': style.fontWeight,
            });
            line = { y, text };
          }
          line.text.textContent += node.data[i];
        }
      }
    }
    return svg;
  }

  function add(k) {
    pins.hidden = false;
    refreshLayout();
    if (windows.has(k)) {
      const el = windows.get(k);
      el.style.zIndex = ++z;
      return el;
    }
    const el = document.createElement('div');
    el.className = 'paperpin';
    el.dataset.key = k;
    el.append($('pin-card').content.cloneNode(true));
    el.querySelector('.fix').append(pinIcon.cloneNode(true));
    const grip = el.querySelector('.grip');
    grip.title = copy.movePins;
    grip.tabIndex = 0;
    grip.setAttribute('aria-label', copy.movePins);
    grip.onkeydown = (event) => {
      const delta = { ArrowLeft: [-8, 0], ArrowRight: [8, 0], ArrowUp: [0, -8], ArrowDown: [0, 8] }[
        event.key
      ];
      if (!delta) return;
      event.preventDefault();
      place(el, el.offsetLeft + delta[0], el.offsetTop + delta[1], el.offsetWidth);
    };
    el.querySelector('.fix').setAttribute('aria-label', copy.unpin);
    el.querySelector('.remove').setAttribute('aria-label', copy.closePin);

    el.querySelector('.pinbar button').textContent = copy.previewCopy;
    el.querySelector('.pinbar button:last-child').textContent = copy.save;
    const pic = el.querySelector('.pinpic');
    if (k === 'selection') {
      pic.append(selectionImage());
    } else if (k === 'graph') {
      const svg = $('preview-sample').cloneNode(true);
      svg.removeAttribute('id');
      svg.removeAttribute('class');
      svg.querySelectorAll('[id]').forEach((n) => n.removeAttribute('id'));
      pic.append(svg);
    } else pic.append($(k).content.cloneNode(true));
    const bounds = pic.querySelector('svg').viewBox.baseVal;
    el.querySelector('.pinbar span').textContent = bounds.width * 3 + ' × ' + bounds.height * 3;
    pins.append(el);
    windows.set(k, el);
    layout(k, el);
    el.style.zIndex = ++z;
    el.querySelectorAll('.fix,.remove').forEach((b) => (b.onclick = () => drop(k)));
    el.querySelectorAll('.pinbar button').forEach((b, i) => (b.onclick = () => output(el, i)));
    pic.draggable = true;
    pic.ondragstart = (e) => {
      e.dataTransfer.setData('application/x-sniptick', k);
    };
    pic.ondblclick = () => zoom(el, el.offsetWidth > size() + 1 ? size() : size() * 1.55);
    el.addEventListener(
      'wheel',
      (e) => {
        if (e.deltaY && (e.ctrlKey || el.contains(document.activeElement))) {
          e.preventDefault();
          zoom(el, el.offsetWidth * Math.exp(Math.max(-0.18, Math.min(0.18, -e.deltaY * 0.003))));
        }
      },
      { passive: false },
    );
    el.onpointerdown = (e) => {
      if (!e.isPrimary || e.button !== 0) return;
      el.style.zIndex = ++z;
      if (!e.target.closest('button')) grip.focus({ preventScroll: true });
      const c = e.target.dataset.c;
      if (!c && !e.target.closest('.grip')) return;
      e.preventDefault();
      el.setPointerCapture(e.pointerId);
      const x = e.clientX,
        y = e.clientY,
        l = el.offsetLeft,
        t = el.offsetTop,
        w = el.offsetWidth,
        h = el.offsetHeight;
      el.onpointermove = (a) => {
        const scale = desk.getBoundingClientRect().width / desk.offsetWidth,
          dx = (a.clientX - x) / scale,
          dy = (a.clientY - y) / scale;
        if (!c) return place(el, l + dx, t + dy, w, !a.altKey);
        const dw = c[1] === 'w' ? -dx : dx,
          dh = c[0] === 'n' ? -dy : dy;
        place(el, l, t, w + (Math.abs(dw) > Math.abs(dh) ? dw : dh * 1.65));
        place(
          el,
          l + (c[1] === 'w' ? w - el.offsetWidth : 0),
          t + (c[0] === 'n' ? h - el.offsetHeight : 0),
          el.offsetWidth,
        );
      };
      el.onlostpointercapture = () => (el.onpointermove = null);
    };
    sync();
    return el;
  }
  function show(k, copyImage = false) {
    if (!copyImage && windows.has(k) && !pins.hidden) {
      drop(k);
      return;
    }
    const el = add(k);
    sync();
    el.querySelector('.grip').focus({ preventScroll: true });
    setMsg(tips);
    if (copyImage) output(el, false);
    desk.scrollIntoView({
      block: 'center',
      behavior: matchMedia('(prefers-reduced-motion:reduce)').matches ? 'instant' : 'smooth',
    });
  }
  $('pin-selection').onclick = () => {
    drop('selection');
    show('selection', true);
  };
  $('pin-btn').dataset.source = 'graph';
  for (const button of document.querySelectorAll('[data-source]')) {
    button.addEventListener('click', () => show(button.dataset.source));
  }
  toggle.onclick = () => {
    pins.hidden = !pins.hidden;
    refreshLayout();
    setMsg(pins.hidden ? copy.showPins : tips);
    sync();
  };
  desk.addEventListener('pointerdown', (e) => {
    if (!e.target.closest('.paperpin') && document.activeElement?.classList?.contains('grip')) {
      document.activeElement.blur();
    }
  });
  function reset() {
    note.replaceChildren(...initialNote.cloneNode(true).childNodes);
    windows.clear();
    pins.replaceChildren();
    add('art');
    add('hall');
    setMsg(tips);
    sync();
  }
  $('arrange').onclick = reset;
  reset();
  window.addEventListener('resize', refreshLayout);
  const attach = $('attach');
  function attachSample(svg) {
    const thumbnail = svg.cloneNode(true);
    thumbnail.removeAttribute('id');
    thumbnail.removeAttribute('class');
    thumbnail.setAttribute('width', '56');
    thumbnail.setAttribute('height', '30');
    attach.replaceChildren(thumbnail, document.createTextNode(copy.attached));
  }
  $('float-card').ondragstart = (e) => e.dataTransfer.setData('application/x-sniptick', 'preview');
  attach.onclick = () => attachSample($('preview-sample'));
  const issue = attach.closest('.issue-doc');
  issue.ondragover = (e) => {
    if (e.dataTransfer.types.includes('application/x-sniptick')) e.preventDefault();
  };
  issue.ondrop = (e) => {
    const key = e.dataTransfer.getData('application/x-sniptick');
    const svg = key === 'preview' ? $('preview-sample') : windows.get(key)?.querySelector('svg');
    if (svg) {
      e.preventDefault();
      attachSample(svg);
    }
  };
  $('save-sample').onclick = () => output($('float-card'), true);
})();
