  directives.push(function (el, scope) {
    var expr = getAttr(el, 'show');
    if (expr === null) return;
    var initial = el.style.display === 'none' ? '' : el.style.display;
    createEffect(function () {
      var val = Boolean(evalExpr(expr, scope, { $el: el }));
      el.style.display = val ? initial : 'none';
    });
  });