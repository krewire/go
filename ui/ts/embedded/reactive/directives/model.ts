  directives.push(function (el, scope) {
    Array.prototype.slice.call(el.attributes).forEach(function (attr) {
      var name = attr.name;
      var rest = null;
      if (name === P + 'model' || name.indexOf(P + 'model.') === 0) rest = name.slice((P + 'model').length);
      else if (name === 'data-' + P + 'model' || name.indexOf('data-' + P + 'model.') === 0) rest = name.slice(('data-' + P + 'model').length);
      if (rest === null) return;
      var mods = rest ? rest.slice(1).split('.') : [];
      var prop = attr.value.trim();
      var isCheckbox = el.type === 'checkbox';
      var isRadio = el.type === 'radio';
      createEffect(function () {
        var val = evalExpr(prop, scope);
        if (isCheckbox) el.checked = Boolean(val);
        else if (isRadio) el.checked = String(val) === el.value;
        else el.value = val == null ? '' : String(val);
      });
      var evtName = (el.tagName === 'SELECT' || isCheckbox || isRadio || mods.indexOf('lazy') !== -1) ? 'change' : 'input';
      el.addEventListener(evtName, function () {
        var v = isCheckbox ? el.checked : el.value;
        if (mods.indexOf('trim') !== -1 && typeof v === 'string') v = v.trim();
        if (mods.indexOf('number') !== -1 && v !== '') v = Number(v);
        evalExpr(prop + ' = __krwV', scope, { __krwV: v });
      });
    });
  });