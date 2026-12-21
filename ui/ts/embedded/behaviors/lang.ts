  behaviors.lang = function (scope) {
    qsa(scope, '[data-' + P + 'lang-toggle], [' + P + 'lang-toggle]').forEach(function (btn) {
      if (bound(btn, 'lang')) return;
      btn.addEventListener('click', function () {
        var html = root.document.documentElement;
        var next = (html.lang || 'en').toLowerCase() === 'en' ? 'id' : 'en';
        html.lang = next;
        try { root.localStorage.setItem(P + 'lang', next); } catch (e) {}
        qsa(root.document, '.lang-code').forEach(function (el) { el.textContent = next.toUpperCase(); });
      });
    });
  };