  function copyFallback(text, done) {
    try {
      var ta = root.document.createElement('textarea');
      ta.value = text;
      ta.style.position = 'fixed';
      ta.style.left = '-9999px';
      ta.style.opacity = '0';
      root.document.body.appendChild(ta);
      ta.focus();
      ta.select();
      if (root.document.execCommand('copy')) done();
      root.document.body.removeChild(ta);
    } catch (e) {}
  }
  function copyText(text, btn) {
    if (!text) return;
    var done = function () {
      if (!btn) return;
      var orig = btn.getAttribute('data-' + P + 'copy-label') || btn.textContent;
      btn.setAttribute('data-' + P + 'copy-label', orig);
      btn.setAttribute('data-copied', 'true');
      btn.classList.add('copied');
      btn.textContent = btn.getAttribute('data-' + P + 'copied-text') || 'Copied';
      root.setTimeout(function () {
        btn.removeAttribute('data-copied');
        btn.classList.remove('copied');
        btn.textContent = orig;
      }, 1800);
    };
    if (root.navigator && root.navigator.clipboard && root.navigator.clipboard.writeText && root.isSecureContext !== false) {
      root.navigator.clipboard.writeText(text).then(done).catch(function () {
        copyFallback(text, done);
      });
    } else {
      copyFallback(text, done);
    }
  }
  function resolveCopyValue(btn) {
    var scopedSel = btn.getAttribute('data-' + P + 'copy-target') || btn.getAttribute(P + 'copy-target');
    if (scopedSel) {
      var host = btn.closest('.code-window, .terminal, [data-' + P + 'component]') || btn.parentElement;
      var scopedEl = host ? host.querySelector(scopedSel) : null;
      if (scopedEl) {
        return (scopedEl.innerText || scopedEl.textContent || '').replace(/\n$/, '').trim();
      }
    }
    var val = btn.getAttribute('data-' + P + 'copy') || btn.getAttribute(P + 'copy');
    if (!val) return '';
    if (val.charAt(0) === '#' || val.charAt(0) === '.') {
      var target = root.document.querySelector(val);
      return target ? (target.innerText || target.textContent || '').replace(/\n$/, '').trim() : '';
    }
    return val;
  }
  behaviors.copy = function (scope) {
    qsa(scope, '[data-' + P + 'copy], [' + P + 'copy], [data-' + P + 'copy-target], [' + P + 'copy-target]').forEach(function (btn) {
      if (bound(btn, 'copy')) return;
      btn.addEventListener('click', function () {
        copyText(resolveCopyValue(btn), btn);
      });
    });
  };
  api.copy = function (text) { copyText(text, null); };
