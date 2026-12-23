  function setModal(id, open) {
    var el = typeof id === 'string' ? root.document.getElementById(id) : id;
    if (!el) return;
    el.setAttribute('data-state', open ? 'open' : 'closed');
    el.setAttribute('aria-hidden', open ? 'false' : 'true');
    if (open) el.classList.remove(P + 'hidden', 'hidden');
    else el.classList.add(P + 'hidden');
  }
  behaviors.modal = function (scope) {
    qsa(scope, '[data-' + P + 'modal-open], [' + P + 'modal-open]').forEach(function (btn) {
      if (bound(btn, 'modal-open')) return;
      btn.addEventListener('click', function () { setModal(btn.getAttribute('data-' + P + 'modal-open') || btn.getAttribute(P + 'modal-open'), true); });
    });
    qsa(scope, '[data-' + P + 'modal-close], [' + P + 'modal-close]').forEach(function (btn) {
      if (bound(btn, 'modal-close')) return;
      btn.addEventListener('click', function () {
        var id = btn.getAttribute('data-' + P + 'modal-close') || btn.getAttribute(P + 'modal-close');
        setModal(id && id !== 'true' ? id : btn.closest('[data-' + P + 'modal], [' + P + 'modal], .modal'), false);
      });
    });
    qsa(scope, '[data-' + P + 'modal], [' + P + 'modal]').forEach(function (m) {
      if (bound(m, 'modal')) return;
      m.addEventListener('click', function (e) { if (e.target === m) setModal(m, false); });
    });
    if (!root.__krwEscModal) {
      root.__krwEscModal = true;
      root.document.addEventListener('keydown', function (e) {
        if (e.key === 'Escape') {
          qsa(root.document, '[data-' + P + 'modal][data-state="open"], [' + P + 'modal][data-state="open"]').forEach(function (m) { setModal(m, false); });
        }
      });
    }
  };
  api.openModal = function (id) { setModal(id, true); };
  api.closeModal = function (id) { setModal(id, false); };