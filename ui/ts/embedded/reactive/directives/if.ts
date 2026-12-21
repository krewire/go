  directives.push(function (el, scope) {
    var expr = getAttr(el, 'if');
    if (expr === null || el.tagName !== 'TEMPLATE') return;
    var mounted = null;
    var anchor = root.document.createComment('kui-if');
    el.parentNode.insertBefore(anchor, el.nextSibling);
    createEffect(function () {
      var show = Boolean(evalExpr(expr, scope));
      if (show && !mounted) {
        var frag = el.content.cloneNode(true);
        mounted = Array.prototype.slice.call(frag.childNodes);
        anchor.parentNode.insertBefore(frag, anchor);
        mounted.forEach(function (n) { if (n.nodeType === 1) walkScope(n, scope); });
      } else if (!show && mounted) {
        mounted.forEach(function (n) { if (n.parentNode) n.parentNode.removeChild(n); });
        mounted = null;
      }
    });
  });