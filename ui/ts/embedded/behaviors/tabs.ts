  behaviors.tabs = function (scope) {
    qsa(scope, '[data-' + P + 'tabs], [' + P + 'tabs]').forEach(function (group) {
      if (bound(group, 'tabs')) return;
      var tabs = qsa(group, '[data-' + P + 'tab], [' + P + 'tab]');
      function activate(tab) {
        var targetId = tab.getAttribute('data-' + P + 'tab') || tab.getAttribute(P + 'tab');
        tabs.forEach(function (t) {
          var active = t === tab;
          t.setAttribute('aria-selected', active ? 'true' : 'false');
          t.setAttribute('data-state', active ? 'active' : 'inactive');
          var pid = t.getAttribute('data-' + P + 'tab') || t.getAttribute(P + 'tab');
          var panel = pid ? root.document.getElementById(pid) : null;
          if (panel) {
            panel.hidden = !active;
            panel.setAttribute('data-state', active ? 'open' : 'closed');
          }
        });
        if (targetId) {
          var el = root.document.getElementById(targetId);
          if (el) el.hidden = false;
        }
      }
      tabs.forEach(function (t, idx) {
        t.addEventListener('click', function () { activate(t); });
        t.addEventListener('keydown', function (e) {
          if (e.key === 'ArrowRight') { e.preventDefault(); var n = tabs[(idx + 1) % tabs.length]; n.focus(); activate(n); }
          if (e.key === 'ArrowLeft') { e.preventDefault(); var p = tabs[(idx - 1 + tabs.length) % tabs.length]; p.focus(); activate(p); }
        });
      });
    });
  };