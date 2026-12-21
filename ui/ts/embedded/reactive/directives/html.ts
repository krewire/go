  directives.push(function (el, scope) {
    var expr = getAttr(el, 'html');
    if (expr === null) return;
    createEffect(function () {
      var val = evalExpr(expr, scope, { $el: el });
      el.innerHTML = val == null ? '' : String(val);
    });
  });