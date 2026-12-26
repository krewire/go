  behaviors.reveal = function (scope) {
    var selector = '[animate\\:onscroll], [animate\\:reveal], [data-' + P + 'reveal], [' + P + 'reveal], [data-' + P + 'onscroll], [' + P + 'onscroll]';
    var items = qsa(scope, selector);
    if (!items.length) return;
    if (root.document && root.document.documentElement) {
      root.document.documentElement.classList.add(P + 'reveal-ready');
    }
    var reduced = root.matchMedia && root.matchMedia('(prefers-reduced-motion: reduce)').matches;
    function readAttr(el, name) {
      return el.getAttribute('animate:onscroll.' + name) ||
        el.getAttribute('animate:reveal.' + name) ||
        el.getAttribute('animate:' + name) ||
        el.getAttribute('data-' + P + name) ||
        el.getAttribute(P + name) || '';
    }
    function dispatch(el, name) {
      if (typeof root.CustomEvent === 'function') {
        el.dispatchEvent(new root.CustomEvent(name, { bubbles: false, detail: { el: el } }));
      }
    }
    function showEl(el) {
      var delay = Number(readAttr(el, 'delay') || 0);
      var duration = Number(readAttr(el, 'duration') || 0);
      if (delay > 0 && !reduced) el.style.transitionDelay = delay + 'ms';
      if (duration > 0 && !reduced) el.style.transitionDuration = duration + 'ms';
      el.classList.remove(P + 'reveal-out');
      el.classList.add(P + 'reveal-in');
      el.setAttribute('data-state', 'entered');
      dispatch(el, 'enter');
    }
    function hideEl(el) {
      el.style.transitionDelay = '0ms';
      el.classList.remove(P + 'reveal-in');
      el.classList.add(P + 'reveal-out');
      el.setAttribute('data-state', 'left');
      dispatch(el, 'leave');
    }
    if (reduced || !('IntersectionObserver' in root)) {
      items.forEach(showEl);
      return;
    }
    function getObserver(threshold) {
      root.__krwRevealObsMap = root.__krwRevealObsMap || {};
      var key = String(threshold);
      if (!root.__krwRevealObsMap[key]) {
        root.__krwRevealObsMap[key] = new root.IntersectionObserver(function (entries) {
          entries.forEach(function (entry) {
            var el = entry.target;
            var once = (readAttr(el, 'once') || 'true') !== 'false';
            if (entry.isIntersecting) {
              showEl(el);
              if (once) root.__krwRevealObsMap[key].unobserve(el);
            } else if (!once && el.getAttribute('data-state') === 'entered') {
              hideEl(el);
            }
          });
        }, { threshold: threshold, rootMargin: '0px 0px -32px 0px' });
      }
      return root.__krwRevealObsMap[key];
    }
    items.forEach(function (el) {
      if (bound(el, 'reveal')) return;
      var rawThreshold = readAttr(el, 'threshold');
      var threshold = rawThreshold !== '' ? Number(rawThreshold) : 0.08;
      if (isNaN(threshold) || threshold < 0 || threshold > 1) threshold = 0.08;
      var once = (readAttr(el, 'once') || 'true') !== 'false';
      var rect = el.getBoundingClientRect();
      if (rect.top < (root.innerHeight || 800) * 0.96 && rect.bottom > 0) {
        showEl(el);
        if (!once) getObserver(threshold).observe(el);
      } else {
        getObserver(threshold).observe(el);
      }
    });
  };
