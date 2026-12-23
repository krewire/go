  behaviors['code-input'] = function (scope) {
    qsa(scope, '[data-' + P + 'code-inputs]').forEach(function (rootEl) {
      if (bound(rootEl, 'code-input')) return;
      var hidden = rootEl.querySelector('[data-' + P + 'code-value], input[type="hidden"]');
      var slots = Array.prototype.slice.call(rootEl.querySelectorAll('[data-' + P + 'code-slot]'));
      if (!slots.length) return;

      function clean(raw) {
        return String(raw || '').toUpperCase().replace(/[^A-Z0-9]/g, '');
      }

      function syncHidden() {
        var joined = slots.map(function (el) { return clean(el.value).slice(0, 1); }).join('');
        if (hidden) {
          hidden.value = joined.length > 4 ? joined.slice(0, 4) + '-' + joined.slice(4, 8) : joined;
        }
      }

      function fillFrom(startIdx, text) {
        var chars = clean(text);
        if (!chars) return;
        var idx = chars.length >= slots.length ? 0 : startIdx;
        for (var i = 0; i < chars.length && (idx + i) < slots.length; i++) {
          slots[idx + i].value = chars.charAt(i);
        }
        syncHidden();
        var nextIdx = Math.min(idx + chars.length, slots.length - 1);
        slots[nextIdx].focus();
        slots[nextIdx].select();
      }

      if (hidden && hidden.value) {
        var initial = clean(hidden.value);
        for (var k = 0; k < slots.length && k < initial.length; k++) {
          slots[k].value = initial.charAt(k);
        }
        syncHidden();
      }

      slots.forEach(function (slot, i) {
        slot.addEventListener('input', function () {
          var v = clean(slot.value);
          if (v.length > 1) {
            fillFrom(i, v);
            return;
          }
          slot.value = v;
          syncHidden();
          if (v && i < slots.length - 1) {
            slots[i + 1].focus();
            slots[i + 1].select();
          }
        });

        slot.addEventListener('keydown', function (e) {
          if (e.key === 'Backspace' && !slot.value && i > 0) {
            slots[i - 1].value = '';
            slots[i - 1].focus();
            syncHidden();
            e.preventDefault();
          } else if (e.key === 'ArrowLeft' && i > 0) {
            slots[i - 1].focus();
            e.preventDefault();
          } else if (e.key === 'ArrowRight' && i < slots.length - 1) {
            slots[i + 1].focus();
            e.preventDefault();
          }
        });

        slot.addEventListener('paste', function (e) {
          var dt = e.clipboardData || (root && root.clipboardData);
          if (!dt) return;
          var text = dt.getData('text');
          if (!text) return;
          e.preventDefault();
          fillFrom(i, text);
        });

        slot.addEventListener('focus', function () {
          slot.select();
        });
      });
    });
  };
