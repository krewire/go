  function setDrawer(el, open) {
    if (typeof el === 'string') el = root.document.getElementById(el);
    if (!el) return;
    el.setAttribute('data-state', open ? 'open' : 'closed');
    el.classList.toggle('drawer-open', open);
    el.classList.toggle('open', open);
    if (el.id) {
      var bd = root.document.getElementById(el.id + '-backdrop') || root.document.querySelector('[data-' + P + 'drawer-backdrop="' + el.id + '"]');
      if (bd) {
        bd.classList.toggle('drawer-open', open);
        bd.classList.toggle('open', open);
      }
      qsa(root.document, '[data-' + P + 'drawer-toggle="' + el.id + '"], [data-' + P + 'drawer-open="' + el.id + '"]').forEach(function (t) {
        t.setAttribute('aria-expanded', open ? 'true' : 'false');
      });
    }
  }
  behaviors.drawer = function (scope) {
    qsa(scope, '[data-' + P + 'drawer-open], [' + P + 'drawer-open]').forEach(function (btn) {
      if (bound(btn, 'drawer-open')) return;
      btn.addEventListener('click', function () { setDrawer(btn.getAttribute('data-' + P + 'drawer-open') || btn.getAttribute(P + 'drawer-open'), true); });
    });
    qsa(scope, '[data-' + P + 'drawer-toggle], [' + P + 'drawer-toggle]').forEach(function (btn) {
      if (bound(btn, 'drawer-toggle')) return;
      btn.addEventListener('click', function () {
        var id = btn.getAttribute('data-' + P + 'drawer-toggle') || btn.getAttribute(P + 'drawer-toggle');
        var el = id ? root.document.getElementById(id) : null;
        if (el) setDrawer(el, !(el.classList.contains('drawer-open') || el.classList.contains('open')));
      });
    });
    qsa(scope, '[data-' + P + 'drawer-close], [' + P + 'drawer-close]').forEach(function (btn) {
      if (bound(btn, 'drawer-close')) return;
      btn.addEventListener('click', function () {
        var id = btn.getAttribute('data-' + P + 'drawer-close') || btn.getAttribute(P + 'drawer-close');
        setDrawer(id && id !== 'true' ? id : btn.closest('[data-' + P + 'drawer], [' + P + 'drawer], .drawer'), false);
      });
    });
    qsa(scope, '[data-' + P + 'drawer] a, .drawer a').forEach(function (a) {
      if (bound(a, 'drawer-link')) return;
      a.addEventListener('click', function () {
        var d = a.closest('[data-' + P + 'drawer], [' + P + 'drawer], .drawer');
        if (d) setDrawer(d, false);
      });
    });
    if (!root.__krwEscDrawer) {
      root.__krwEscDrawer = true;
      root.document.addEventListener('keydown', function (e) {
        if (e.key === 'Escape') {
          qsa(root.document, '[data-' + P + 'drawer].drawer-open, .drawer.drawer-open').forEach(function (d) { setDrawer(d, false); });
        }
      });
    }
  };
  api.openDrawer = function (id) { setDrawer(id, true); };
  api.closeDrawer = function (id) { setDrawer(id, false); };
  api.toggleDrawer = function (id) {
    var el = typeof id === 'string' ? root.document.getElementById(id) : id;
    if (el) setDrawer(el, !(el.classList.contains('drawer-open') || el.classList.contains('open')));
  };