  behaviors['command-palette'] = function (scope) {
    var doc = root.document;
    var palette = doc.querySelector('[data-' + P + 'command-palette], .' + P + 'command-backdrop');
    if (!palette) return;
    function setPalette(open) {
      palette.hidden = !open;
      palette.classList.toggle(P + 'hidden', !open);
      palette.setAttribute('data-state', open ? 'open' : 'closed');
      if (open) {
        var inp = palette.querySelector('input');
        if (inp) root.setTimeout(function () { inp.focus(); inp.select(); }, 20);
      }
    }
    qsa(scope, '[data-' + P + 'command-open], [data-' + P + 'search-trigger]').forEach(function (btn) {
      if (bound(btn, 'command-open')) return;
      btn.addEventListener('click', function (e) { e.preventDefault(); setPalette(true); });
    });
    if (!bound(palette, 'command-palette')) {
      palette.addEventListener('click', function (e) {
        if (e.target === palette) setPalette(false);
      });
      var inp = palette.querySelector('input');
      if (inp) {
        inp.addEventListener('input', function () {
          var q = inp.value.trim().toLowerCase();
          qsa(palette, '.' + P + 'command-item').forEach(function (item) {
            var match = !q || (item.textContent || '').toLowerCase().indexOf(q) !== -1;
            item.style.display = match ? '' : 'none';
          });
        });
      }
    }
    if (!doc.__krwCmdKBound) {
      doc.__krwCmdKBound = true;
      doc.addEventListener('keydown', function (e) {
        if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
          e.preventDefault();
          setPalette(palette.hidden || palette.classList.contains(P + 'hidden'));
        } else if (e.key === 'Escape' && !palette.hidden) {
          setPalette(false);
        }
      });
    }
  };