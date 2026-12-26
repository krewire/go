  function splitClasses(s) {
    return (s || '').trim().split(/\s+/).filter(Boolean);
  }
  function runTransition(el, phase, opts) {
    if (!el) return Promise.resolve();
    opts = opts || {};
    var duration = Number(opts.duration || el.getAttribute('data-' + P + 'duration') || el.getAttribute(P + 'duration') || 260);
    var baseCls = splitClasses(opts.base || el.getAttribute('data-' + P + phase) || el.getAttribute(P + phase) || (P + phase));
    var fromCls = splitClasses(opts.from || el.getAttribute('data-' + P + phase + '-from') || el.getAttribute(P + phase + '-from') || (P + phase + '-from'));
    var toCls = splitClasses(opts.to || el.getAttribute('data-' + P + phase + '-to') || el.getAttribute(P + phase + '-to') || (P + phase + '-to'));
    var reduced = root.matchMedia && root.matchMedia('(prefers-reduced-motion: reduce)').matches;
    if (phase === 'enter') {
      el.classList.remove(P + 'hidden', 'hidden');
      if (el.style.display === 'none') el.style.display = '';
    }
    if (reduced) {
      if (phase === 'leave') el.classList.add(P + 'hidden');
      if (opts.onDone) opts.onDone(el);
      return Promise.resolve(el);
    }
    baseCls.concat(fromCls).forEach(function (c) { el.classList.add(c); });
    void el.offsetWidth;
    return new Promise(function (resolve) {
      root.requestAnimationFrame(function () {
        fromCls.forEach(function (c) { el.classList.remove(c); });
        toCls.forEach(function (c) { el.classList.add(c); });
        var done = false;
        function finish() {
          if (done) return;
          done = true;
          baseCls.concat(toCls).forEach(function (c) { el.classList.remove(c); });
          if (phase === 'leave') el.classList.add(P + 'hidden');
          if (opts.onDone) opts.onDone(el);
          resolve(el);
        }
        el.addEventListener('transitionend', finish, { once: true });
        root.setTimeout(finish, duration + 40);
      });
    });
  }
  behaviors.transition = function () {};
  api.enter = function (el, opts) {
    var node = typeof el === 'string' ? root.document.querySelector(el) : el;
    return runTransition(node, 'enter', opts);
  };
  api.leave = function (el, opts) {
    var node = typeof el === 'string' ? root.document.querySelector(el) : el;
    return runTransition(node, 'leave', opts);
  };