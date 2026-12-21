  behaviors.collapse = function (scope) {
    qsa(scope, '[data-' + P + 'collapse], [' + P + 'collapse]').forEach(function (btn) {
      if (bound(btn, 'collapse')) return;
      btn.addEventListener('click', function () {
        var target = root.document.querySelector(btn.getAttribute('data-' + P + 'collapse') || btn.getAttribute(P + 'collapse'));
        if (!target) return;
        var open = target.getAttribute('data-state') !== 'open';
        target.setAttribute('data-state', open ? 'open' : 'closed');
        target.classList.toggle(P + 'hidden', !open);
        btn.setAttribute('aria-expanded', open ? 'true' : 'false');
      });
    });
  };