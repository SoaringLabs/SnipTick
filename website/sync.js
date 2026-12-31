// Simulate a transfer without ever touching the visitor's clipboard.
(() => {
  const demo = document.querySelector('.handoff-demo');
  if (!demo) return;
  const button = demo.querySelector('button');
  const status = demo.querySelector('[role="status"]');
  const { capture, paste, reset } = button.dataset;
  function show(step) {
    demo.dataset.step = step;
    button.textContent = step === 'ready' ? capture + '  ⌥⇧4' : step === 'copied' ? paste + '  Ctrl + V' : '↻  ' + reset;
    status.textContent = step === 'done' ? status.dataset.done : '';
  }
  button.addEventListener('click', () => {
    show({ ready: 'copied', copied: 'done', done: 'ready' }[demo.dataset.step]);
  });
  show('ready');
  button.hidden = false;
})();
