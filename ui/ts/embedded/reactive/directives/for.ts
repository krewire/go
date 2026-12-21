  directives.push(function (el, scope) {
    var expr = getAttr(el, 'for');
    if (expr === null || el.tagName !== 'TEMPLATE') return;
    var m = expr.match(/^\s*(?:\(([^,]+),\s*([^)]+)\)|([a-zA-Z_$][\w$]*))\s+in\s+(.+)\s*$/);
    if (!m) return;
    var itemVar = (m[1] || m[3]).trim();
    var idxVar = m[2] ? m[2].trim() : '$index';
    var listExpr = m[4].trim();
    var anchor = root.document.createComment('kui-for');
    el.parentNode.insertBefore(anchor, el.nextSibling);
    var nodes = [];
    createEffect(function () {
      nodes.forEach(function (n) { if (n.parentNode) n.parentNode.removeChild(n); });
      nodes = [];
      var items = evalExpr(listExpr, scope) || [];
      if (typeof items === 'number') {
        var arr = [];
        for (var n = 0; n < items; n++) arr.push(n + 1);
        items = arr;
      }
      Array.prototype.forEach.call(items, function (item, idx) {
        var childScope = Object.create(scope);
        childScope[itemVar] = item;
        childScope[idxVar] = idx;
        var frag = el.content.cloneNode(true);
        var children = Array.prototype.slice.call(frag.childNodes);
        anchor.parentNode.insertBefore(frag, anchor);
        children.forEach(function (ch) {
          nodes.push(ch);
          if (ch.nodeType === 1) walkScope(ch, childScope);
        });
      });
    });
  });