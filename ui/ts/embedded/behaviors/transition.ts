  function splitClasses(s) {
    return (s || '').trim().split(/\s+/).filter(Boolean);
  }
  function getAnimAttr(el, keys) {
    for (var i = 0; i < keys.length; i++) {
      var v = el.getAttribute(keys[i]);
      if (v !== null && v !== '') return v;
    }
    return '';
  }
  function hasAnimAttr(el, phase) {
    return el.hasAttribute('animate:' + phase) ||
      el.hasAttribute('data-' + P + phase) ||
      el.hasAttribute(P + phase) ||
      el.hasAttribute('transition');
  }
  function runTransition(el, phase, opts) {
    if (!el) return Promise.resolve();
    opts = opts || {};
    var duration = Number(opts.duration || getAnimAttr(el, [
      'animate:' + phase + '.duration',
      'animate:duration',
      'data-' + P + phase + '-duration',
      'data-' + P + 'duration',
      P + 'duration'
    ]) || 260);
    var delay = Number(opts.delay || getAnimAttr(el, [
      'animate:' + phase + '.delay',
      'animate:delay',
      'data-' + P + phase + '-delay',
      'data-' + P + 'delay',
      P + 'delay'
    ]) || 0);
    var baseCls = splitClasses(opts.base || getAnimAttr(el, [
      'animate:' + phase,
      'data-' + P + phase,
      P + phase
    ]) || (P + phase));
    var fromCls = splitClasses(opts.from || getAnimAttr(el, [
      'animate:' + phase + '.from',
      'animate:' + phase + '-from',
      'data-' + P + phase + '-from',
      P + phase + '-from'
    ]) || (P + phase + '-from'));
    var toCls = splitClasses(opts.to || getAnimAttr(el, [
      'animate:' + phase + '.to',
      'animate:' + phase + '-to',
      'data-' + P + phase + '-to',
      P + phase + '-to'
    ]) || (P + phase + '-to'));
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
    var prevDuration = el.style.transitionDuration;
    var prevDelay = el.style.transitionDelay;
    if (duration > 0) el.style.transitionDuration = duration + 'ms';
    if (delay > 0) el.style.transitionDelay = delay + 'ms';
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
          el.style.transitionDuration = prevDuration;
          el.style.transitionDelay = prevDelay;
          if (phase === 'leave') el.classList.add(P + 'hidden');
          if (opts.onDone) opts.onDone(el);
          resolve(el);
        }
        el.addEventListener('transitionend', finish, { once: true });
        root.setTimeout(finish, duration + delay + 40);
      });
    });
  }
  behaviors.transition = function () {};
  api.hasTransition = hasAnimAttr;
  api.enter = function (el, opts) {
    var node = typeof el === 'string' ? root.document.querySelector(el) : el;
    return runTransition(node, 'enter', opts);
  };
  api.leave = function (el, opts) {
    var node = typeof el === 'string' ? root.document.querySelector(el) : el;
    return runTransition(node, 'leave', opts);
  };
