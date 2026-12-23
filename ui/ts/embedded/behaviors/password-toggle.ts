  behaviors['password-toggle'] = function (scope) {
    qsa(scope, '[data-' + P + 'toggle-password]').forEach(function (btn) {
      if (bound(btn, 'password-toggle')) return;
      btn.addEventListener('click', function () {
        var wrap = btn.closest('.' + P + 'password-wrap');
        var inp = wrap ? wrap.querySelector('input') : null;
        if (!inp) return;
        var show = inp.type === 'password';
        inp.type = show ? 'text' : 'password';
        btn.setAttribute('aria-pressed', show ? 'true' : 'false');
      });
    });
  };