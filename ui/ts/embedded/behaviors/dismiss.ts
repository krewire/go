  behaviors.dismiss = function (scope) {
    qsa(scope, '[data-' + P + 'dismiss], [' + P + 'dismiss]').forEach(function (btn) {
      if (bound(btn, 'dismiss')) return;
      btn.addEventListener('click', function () {
        var sel = btn.getAttribute('data-' + P + 'dismiss') || btn.getAttribute(P + 'dismiss');
        var target = sel && sel !== 'true'
          ? (root.document.querySelector(sel) || btn.closest(sel))
          : btn.closest('.alert, .toast, [data-' + P + 'alert], [data-' + P + 'toast]');
        if (target) {
          target.setAttribute('data-state', 'closed');
          target.classList.add(P + 'hidden');
        }
      });
    });
  };