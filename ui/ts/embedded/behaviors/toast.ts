  function ensureToaster() {
    var box = root.document.querySelector('[data-' + P + 'toaster], .' + P + 'toaster');
    if (!box) {
      box = root.document.createElement('div');
      box.className = P + 'toaster';
      box.setAttribute('role', 'status');
      box.setAttribute('aria-live', 'polite');
      root.document.body.appendChild(box);
    }
    return box;
  }
  api.toast = function (message, opts) {
    opts = opts || {};
    var variant = opts.variant || 'info';
    var duration = typeof opts.duration === 'number' ? opts.duration : 3600;
    var box = ensureToaster();
    var item = root.document.createElement('div');
    item.className = P + 'toast-item ' + P + 'toast-item-' + variant;
    var text = root.document.createElement('span');
    text.textContent = String(message);
    item.appendChild(text);
    var closeBtn = root.document.createElement('button');
    closeBtn.type = 'button';
    closeBtn.setAttribute('aria-label', 'Dismiss notification');
    closeBtn.className = P + 'copy-btn';
    closeBtn.textContent = '×';
    closeBtn.addEventListener('click', function () { item.remove(); });
    item.appendChild(closeBtn);
    box.appendChild(item);
    if (duration > 0) {
      root.setTimeout(function () { if (item.parentNode) item.remove(); }, duration);
    }
    return item;
  };
  behaviors.toast = function (scope) {
    qsa(scope, '[data-' + P + 'toast-trigger]').forEach(function (btn) {
      if (bound(btn, 'toast-trigger')) return;
      btn.addEventListener('click', function () {
        var msg = btn.getAttribute('data-' + P + 'toast-trigger') || 'Done';
        var variant = btn.getAttribute('data-' + P + 'toast-variant') || 'info';
        api.toast(msg, { variant: variant });
      });
    });
  };