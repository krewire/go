  var keyMap = {
    enter: 'Enter',
    escape: 'Escape',
    esc: 'Escape',
    tab: 'Tab',
    space: ' ',
    up: 'ArrowUp',
    down: 'ArrowDown',
    left: 'ArrowLeft',
    right: 'ArrowRight',
    'arrow-up': 'ArrowUp',
    'arrow-down': 'ArrowDown',
    'arrow-left': 'ArrowLeft',
    'arrow-right': 'ArrowRight'
  };
  directives.push(function (el, scope) {
    Array.prototype.slice.call(el.attributes).forEach(function (attr) {
      var name = attr.name;
      var raw = null;
      if (name.indexOf(P + 'on:') === 0) raw = name.slice((P + 'on:').length);
      else if (name.indexOf('data-' + P + 'on:') === 0) raw = name.slice(('data-' + P + 'on:').length);
      else if (name.charAt(0) === '@' && name.length > 1) raw = name.slice(1);
      if (!raw) return;
      var parts = raw.split('.');
      var evt = parts[0];
      var mods = parts.slice(1);
      var expr = attr.value;
      var target = mods.indexOf('window') !== -1 ? root : (mods.indexOf('document') !== -1 ? root.document : el);
      var handler = function (e) {
        if (mods.indexOf('outside') !== -1 && el.contains(e.target)) return;
        if (mods.indexOf('self') !== -1 && e.target !== el) return;
        if (mods.indexOf('ctrl') !== -1 && !e.ctrlKey) return;
        if (mods.indexOf('shift') !== -1 && !e.shiftKey) return;
        if (mods.indexOf('alt') !== -1 && !e.altKey) return;
        if (mods.indexOf('meta') !== -1 && !e.metaKey) return;
        for (var i = 0; i < mods.length; i++) {
          var wantKey = keyMap[mods[i]];
          if (wantKey && e.key !== wantKey) return;
        }
        if (mods.indexOf('prevent') !== -1) e.preventDefault();
        if (mods.indexOf('stop') !== -1) e.stopPropagation();
        evalExpr(expr, scope, { $event: e, $el: el });
      };
      if (mods.indexOf('outside') !== -1) target = root.document;
      target.addEventListener(evt, handler, { once: mods.indexOf('once') !== -1 });
    });
  });