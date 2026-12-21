  directives.push(function (el, scope) {
    var expr = getAttr(el, 'text');
    if (expr === null) return;
    createEffect(function () {
      var val = evalExpr(expr, scope, { $el: el });
      el.textContent = val == null ? '' : String(val);
    });
  });