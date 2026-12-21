  behaviors.reveal = function (scope) {
    var items = qsa(scope, '[data-' + P + 'reveal], [' + P + 'reveal]');
    if (!items.length) return;
    var reduced = root.matchMedia && root.matchMedia('(prefers-reduced-motion: reduce)').matches;
    function showEl(el) {
      var delay = Number(el.getAttribute('data-' + P + 'delay') || el.getAttribute(P + 'delay') || 0);
      if (delay > 0 && !reduced) {
        el.style.transitionDelay = delay + 'ms';
      }
      el.classList.remove(P + 'reveal-out');
      el.classList.add(P + 'reveal-in');
      el.setAttribute('data-state', 'entered');
    }
    function hideEl(el) {
      el.style.transitionDelay = '0ms';
      el.classList.remove(P + 'reveal-in');
      el.classList.add(P + 'reveal-out');
      el.setAttribute('data-state', 'left');
    }
    if (reduced || !('IntersectionObserver' in root)) {
      items.forEach(showEl);
      return;
    }
    if (!root.__kuiRevealObs) {
      root.__kuiRevealObs = new root.IntersectionObserver(function (entries) {
        entries.forEach(function (entry) {
          var el = entry.target;
          var once = (el.getAttribute('data-' + P + 'once') || el.getAttribute(P + 'once') || 'true') !== 'false';
          if (entry.isIntersecting) {
            showEl(el);
            if (once) root.__kuiRevealObs.unobserve(el);
          } else if (!once && el.getAttribute('data-state') === 'entered') {
            hideEl(el);
          }
        });
      }, { threshold: 0.08, rootMargin: '0px 0px -32px 0px' });
    }
    items.forEach(function (el) {
      if (bound(el, 'reveal')) return;
      var rect = el.getBoundingClientRect();
      if (rect.top < (root.innerHeight || 800) * 0.96 && rect.bottom > 0) {
        showEl(el);
        var once = (el.getAttribute('data-' + P + 'once') || el.getAttribute(P + 'once') || 'true') !== 'false';
        if (!once) root.__kuiRevealObs.observe(el);
      } else {
        root.__kuiRevealObs.observe(el);
      }
    });
  };