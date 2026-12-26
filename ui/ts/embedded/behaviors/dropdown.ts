  behaviors.dropdown = function (scope) {
    function setDropdown(dd, open) {
      var trigger = dd.querySelector('[data-' + P + 'dropdown-trigger], [' + P + 'dropdown-trigger]');
      var menu = dd.querySelector('[data-' + P + 'dropdown-menu], [' + P + 'dropdown-menu]');
      if (!trigger || !menu) return;
      menu.setAttribute('data-state', open ? 'open' : 'closed');
      menu.classList.toggle(P + 'hidden', !open);
      trigger.setAttribute('aria-expanded', open ? 'true' : 'false');
    }
    qsa(scope, '[data-' + P + 'dropdown], [' + P + 'dropdown]').forEach(function (dd) {
      if (bound(dd, 'dropdown')) return;
      var trigger = dd.querySelector('[data-' + P + 'dropdown-trigger], [' + P + 'dropdown-trigger]');
      var menu = dd.querySelector('[data-' + P + 'dropdown-menu], [' + P + 'dropdown-menu]');
      if (!trigger || !menu) return;
      trigger.addEventListener('click', function (e) {
        e.stopPropagation();
        setDropdown(dd, menu.getAttribute('data-state') !== 'open');
      });
      trigger.addEventListener('keydown', function (e) {
        if (e.key === 'Enter' || e.key === ' ') {
          e.preventDefault();
          setDropdown(dd, menu.getAttribute('data-state') !== 'open');
        } else if (e.key === 'Escape') {
          setDropdown(dd, false);
        }
      });
    });
    if (!root.__krwDropdownDoc) {
      root.__krwDropdownDoc = true;
      root.document.addEventListener('click', function (e) {
        qsa(root.document, '[data-' + P + 'dropdown-menu][data-state="open"], [' + P + 'dropdown-menu][data-state="open"]').forEach(function (m) {
          m.setAttribute('data-state', 'closed');
          m.classList.add(P + 'hidden');
        });
        qsa(root.document, 'details.dropdown[open], details.dropdown-container[open], details[data-' + P + 'component="Dropdown"][open]').forEach(function (d) {
          if (!e || !e.target || !d.contains(e.target)) {
            d.removeAttribute('open');
          }
        });
      });
      root.document.addEventListener('keydown', function (e) {
        if (e.key === 'Escape') {
          qsa(root.document, '[data-' + P + 'dropdown-menu][data-state="open"], [' + P + 'dropdown-menu][data-state="open"]').forEach(function (m) {
            m.setAttribute('data-state', 'closed');
            m.classList.add(P + 'hidden');
          });
          qsa(root.document, 'details.dropdown[open], details.dropdown-container[open], details[data-' + P + 'component="Dropdown"][open]').forEach(function (d) {
            d.removeAttribute('open');
          });
        }
      });
    }
  };