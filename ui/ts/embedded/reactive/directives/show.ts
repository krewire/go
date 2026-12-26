  directives.push(function (el, scope) {
    var expr = getAttr(el, 'show');
    if (expr === null) return;
    var initial = el.style.display === 'none' ? '' : el.style.display;
    var useTransition = el.hasAttribute('animate:enter') ||
      el.hasAttribute('animate:leave') ||
      hasAttr(el, 'transition') ||
      hasAttr(el, 'enter') ||
      hasAttr(el, 'leave');
    var first = true;
    createEffect(function () {
      var val = Boolean(evalExpr(expr, scope, { $el: el }));
      if (first || !useTransition || !api.enter || !api.leave) {
        first = false;
        el.style.display = val ? initial : 'none';
        return;
      }
      if (val) {
        el.style.display = initial;
        api.enter(el);
      } else {
        api.leave(el, {
          onDone: function () {
            if (!Boolean(evalExpr(expr, scope, { $el: el }))) {
              el.style.display = 'none';
            }
          }
        });
      }
    });
  });
