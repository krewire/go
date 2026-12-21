  directives.push(function (el, scope) {
    var expr = getAttr(el, 'effect');
    if (expr === null) return;
    createEffect(function () {
      evalExpr(expr, scope, { $el: el });
    });
  });