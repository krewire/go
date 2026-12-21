  behaviors.sidebar = function (scope) {
    var html = root.document.documentElement;
    qsa(scope, '[data-' + P + 'sidebar-toggle], [' + P + 'sidebar-toggle]').forEach(function (btn) {
      if (bound(btn, 'sidebar')) return;
      btn.addEventListener('click', function () {
        if (root.innerWidth < 1024) {
          html.classList.toggle('sidebar-open');
        } else {
          html.classList.toggle('sidebar-collapsed');
        }
      });
    });
    var closeBtn = root.document.getElementById('site-sidebar-close');
    if (closeBtn && !bound(closeBtn, 'sidebar-close')) {
      closeBtn.addEventListener('click', function () { html.classList.remove('sidebar-open'); });
    }
    var overlay = root.document.getElementById('site-sidebar-overlay');
    if (overlay && !bound(overlay, 'sidebar-overlay')) {
      overlay.addEventListener('click', function () { html.classList.remove('sidebar-open'); });
    }
  };