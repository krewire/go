  directives.push(function (el, scope) {
    Array.prototype.slice.call(el.attributes).forEach(function (attr) {
      var name = attr.name;
      var targetAttr = null;
      if (name.indexOf(P + 'bind:') === 0) targetAttr = name.slice((P + 'bind:').length);
      else if (name.indexOf('data-' + P + 'bind:') === 0) targetAttr = name.slice(('data-' + P + 'bind:').length);
      else if (name.charAt(0) === ':' && name.length > 1) targetAttr = name.slice(1);
      if (!targetAttr) return;
      var expr = attr.value;
      var baseClasses = targetAttr === 'class' ? el.className : '';
      createEffect(function () {
        var val = evalExpr(expr, scope, { $el: el });
        if (targetAttr === 'class') {
          if (typeof val === 'string') {
            el.className = (baseClasses ? baseClasses + ' ' : '') + val;
          } else if (val && typeof val === 'object') {
            Object.keys(val).forEach(function (cls) {
              cls.split(/\s+/).filter(Boolean).forEach(function (c) { el.classList.toggle(c, Boolean(val[cls])); });
            });
          }
        } else if (targetAttr === 'style' && val && typeof val === 'object') {
          Object.keys(val).forEach(function (k) { el.style[k] = val[k]; });
        } else if (val === false || val === null || val === undefined) {
          el.removeAttribute(targetAttr);
        } else {
          el.setAttribute(targetAttr, val === true ? '' : String(val));
        }
      });
    });
  });