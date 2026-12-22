  behaviors.reader = function (scope) {
    var doc = root.document;
    if (!doc) return;

    var sidebar = doc.getElementById('sidebar');
    var toggle = doc.getElementById('sidebar-toggle');
    var closeBtn = doc.getElementById('sidebar-close');
    var overlay = doc.getElementById('sidebar-overlay');
    function setSidebarOpen(open) {
      doc.documentElement.classList.toggle('sidebar-open', open);
      if (toggle) toggle.setAttribute('aria-expanded', open ? 'true' : 'false');
      if (sidebar) sidebar.setAttribute('aria-hidden', open ? 'false' : 'true');
    }
    if (toggle && !bound(toggle, 'reader-toggle')) {
      toggle.addEventListener('click', function (e) {
        e.preventDefault();
        setSidebarOpen(!doc.documentElement.classList.contains('sidebar-open'));
      });
    }
    if (closeBtn && !bound(closeBtn, 'reader-close')) {
      closeBtn.addEventListener('click', function (e) { e.preventDefault(); setSidebarOpen(false); });
    }
    if (overlay && !bound(overlay, 'reader-overlay')) {
      overlay.addEventListener('click', function (e) { e.preventDefault(); setSidebarOpen(false); });
    }
    if (!doc._kuiReaderEscBound) {
      doc._kuiReaderEscBound = true;
      doc.addEventListener('keydown', function (e) { if (e.key === 'Escape') setSidebarOpen(false); });
    }

    qsa(doc, '[data-lang-toggle], .lang-switch').forEach(function (btn) {
      if (bound(btn, 'reader-lang')) return;
      btn.addEventListener('click', function (e) {
        e.preventDefault();
        var path = root.location.pathname;
        var isId = path.indexOf('/id/') !== -1 || path === '/id';
        var target = isId
          ? path.replace(/^\/id(\/|$)/, '/')
          : '/id' + (path.replace(/^\/en(\/|$)/, '/').startsWith('/') ? path.replace(/^\/en(\/|$)/, '/') : '/' + path.replace(/^\/en(\/|$)/, '/'));
        try { root.localStorage.setItem('krewire-lang', isId ? 'en' : 'id'); } catch (_) {}
        root.location.href = target;
      });
    });

    (function () {
      var saved = null;
      try { saved = root.localStorage.getItem('krewire-theme'); } catch (_) {}
      if (saved === 'dark' || saved === 'light') {
        doc.documentElement.setAttribute('data-theme', saved);
        doc.documentElement.classList.toggle('dark', saved === 'dark');
        doc.documentElement.style.colorScheme = saved;
      }
    })();

    qsa(doc, '[data-theme-toggle], .theme-toggle').forEach(function (btn) {
      if (bound(btn, 'reader-theme')) return;
      btn.addEventListener('click', function () {
        if (root.krewireTheme && typeof root.krewireTheme.toggle === 'function') {
          // The page-level theme script (web/docs Theme.Script) already
          // toggles on every [data-theme-toggle] click; toggling here too
          // would flip the theme twice and leave it unchanged.
          if (!root._krewireThemeBound) root.krewireTheme.toggle();
          return;
        }
        var cur = doc.documentElement.getAttribute('data-theme') || 'dark';
        var next = cur === 'dark' ? 'light' : 'dark';
        doc.documentElement.setAttribute('data-theme', next);
        doc.documentElement.classList.toggle('dark', next === 'dark');
        doc.documentElement.style.colorScheme = next;
        try { root.localStorage.setItem('krewire-theme', next); } catch (_) {}
      });
    });

    qsa(doc, '[data-group] .toc-toggle, [data-subgroup] .toc-toggle').forEach(function (btn) {
      if (bound(btn, 'reader-toc-toggle')) return;
      btn.addEventListener('click', function (e) {
        e.preventDefault();
        e.stopPropagation();
        var g = btn.closest('[data-subgroup], [data-group]');
        if (!g) return;
        var open = g.classList.toggle('open');
        btn.setAttribute('aria-expanded', open ? 'true' : 'false');
        try {
          var l = g.querySelector('.toc-link, .toc-sub');
          if (l) root.localStorage.setItem('krewire-toc-' + l.getAttribute('href'), open ? '1' : '0');
        } catch (_) {}
      });
    });

    if (!doc._kuiTocRestored) {
      doc._kuiTocRestored = true;
      try {
        qsa(doc, '[data-group], [data-subgroup]').forEach(function (g) {
          if (g.querySelector('.active')) {
            g.classList.add('open');
            g.classList.add('has-active');
            var b = g.querySelector('.toc-toggle');
            if (b) b.setAttribute('aria-expanded', 'true');
            return;
          }
          var l = g.querySelector('.toc-link, .toc-sub');
          if (!l) return;
          var v = root.localStorage.getItem('krewire-toc-' + l.getAttribute('href'));
          if (v === '0' || v === '1') {
            g.classList.toggle('open', v === '1');
            var tb = g.querySelector('.toc-toggle');
            if (tb) tb.setAttribute('aria-expanded', v === '1' ? 'true' : 'false');
          }
        });
      } catch (_) {}
    }

    var toggleAll = doc.getElementById('toc-toggle-all');
    if (toggleAll && !bound(toggleAll, 'reader-toggle-all')) {
      toggleAll.addEventListener('click', function (e) {
        e.preventDefault();
        var groups = qsa(doc, '[data-group]');
        var anyClosed = groups.some(function (g) { return !g.classList.contains('open'); });
        groups.forEach(function (g) {
          g.classList.toggle('open', anyClosed);
          var b = g.querySelector('.toc-toggle');
          if (b) b.setAttribute('aria-expanded', anyClosed ? 'true' : 'false');
          try {
            var l = g.querySelector('.toc-link');
            if (l) root.localStorage.setItem('krewire-toc-' + l.getAttribute('href'), anyClosed ? '1' : '0');
          } catch (_) {}
        });
      });
    }

    var searchInput = doc.getElementById('toc-search');
    var searchClear = doc.getElementById('toc-search-clear');
    var searchKbd = doc.getElementById('toc-search-kbd');
    var noResults = doc.getElementById('toc-no-results');
    if (searchInput && !bound(searchInput, 'reader-search')) {
      searchInput.addEventListener('input', function () {
        var q = searchInput.value.trim().toLowerCase();
        if (searchClear) searchClear.style.display = q ? 'inline-flex' : 'none';
        if (searchKbd) searchKbd.style.display = q ? 'none' : '';
        var matchCount = 0;
        qsa(doc, '#sidebar-toc > *').forEach(function (el) {
          if (!q) {
            el.style.display = '';
            if (el.hasAttribute('data-group')) {
              qsa(el, '.toc-sub').forEach(function (s) { s.style.display = ''; });
            }
            return;
          }
          if (el.hasAttribute('data-group')) {
            var pLink = el.querySelector('.toc-link');
            var parentMatch = ((pLink && pLink.textContent) || '').toLowerCase().indexOf(q) !== -1;
            var subMatches = 0;
            qsa(el, '.toc-sub').forEach(function (s) {
              var m = (s.textContent || '').toLowerCase().indexOf(q) !== -1;
              s.style.display = (m || parentMatch) ? '' : 'none';
              if (m) subMatches++;
            });
            if (parentMatch || subMatches > 0) {
              el.style.display = '';
              el.classList.add('open');
              var b = el.querySelector('.toc-toggle');
              if (b) b.setAttribute('aria-expanded', 'true');
              matchCount += (parentMatch ? 1 : 0) + subMatches;
            } else {
              el.style.display = 'none';
            }
          } else {
            var match = (el.textContent || '').toLowerCase().indexOf(q) !== -1;
            el.style.display = match ? '' : 'none';
            if (match) matchCount++;
          }
        });
        if (noResults) noResults.style.display = (q && matchCount === 0) ? 'block' : 'none';
      });
      if (searchClear) {
        searchClear.addEventListener('click', function () {
          searchInput.value = '';
          searchInput.dispatchEvent(new root.Event('input'));
          searchInput.focus();
        });
      }
      if (!doc._kuiSearchHotkeyBound) {
        doc._kuiSearchHotkeyBound = true;
        doc.addEventListener('keydown', function (e) {
          var tag = (e.target && e.target.tagName) || '';
          if (tag === 'INPUT' || tag === 'TEXTAREA' || (e.target && e.target.isContentEditable)) return;
          if (e.key === '/' && !e.ctrlKey && !e.metaKey && !e.altKey) {
            e.preventDefault();
            searchInput.focus();
            searchInput.select();
          }
        });
      }
      searchInput.addEventListener('keydown', function (e) {
        if (e.key === 'Escape') {
          if (searchInput.value) {
            searchInput.value = '';
            searchInput.dispatchEvent(new root.Event('input'));
          } else {
            searchInput.blur();
          }
        }
      });
    }

    qsa(doc, '.chapter pre').forEach(function (pre) {
      if (pre.closest('.terminal') || pre.closest('.code-window') || pre.closest('.code-block-wrapper')) return;
      if (pre.querySelector('.code-copy-btn')) return;
      var wrapper = doc.createElement('div');
      wrapper.className = 'code-block-wrapper';
      pre.parentNode.insertBefore(wrapper, pre);
      wrapper.appendChild(pre);
      var btn = doc.createElement('button');
      btn.className = 'code-copy-btn';
      btn.setAttribute('type', 'button');
      btn.setAttribute('aria-label', 'Copy code to clipboard');
      btn.innerHTML = '<span class="copy-txt">Copy</span>';
      btn.addEventListener('click', function () {
        var code = pre.querySelector('code');
        var text = (code ? code.innerText : pre.innerText).replace(/\n$/, '');
        var done = function () {
          btn.innerHTML = '<span class="copy-txt copied">✓ Copied</span>';
          root.setTimeout(function () { btn.innerHTML = '<span class="copy-txt">Copy</span>'; }, 2000);
        };
        if (root.navigator && root.navigator.clipboard && root.navigator.clipboard.writeText) {
          root.navigator.clipboard.writeText(text).then(done).catch(function () {});
        }
      });
      wrapper.appendChild(btn);
    });

    qsa(doc, 'pre code').forEach(function (code) {
      if (!bound(code, 'terminal-prompt') && (code.innerText || '').indexOf('$ ') !== -1) {
        code.innerHTML = code.innerHTML.replace(/(^|\n)(\$\s)/g, '$1<span class="terminal-prompt">$2</span>');
      }
    });

    var article = doc.getElementById('docContent');
    var tocContainer = doc.getElementById('rightRailTOC');
    if (article && tocContainer && !bound(tocContainer, 'right-rail')) {
      var headings = qsa(article, 'h2, h3');
      if (headings.length === 0) {
        tocContainer.innerHTML = '<span style="font-size:0.8rem;color:var(--fg-muted)">No sub-sections</span>';
      } else {
        headings.forEach(function (h, i) {
          if (!h.id) {
            h.id = 'heading-' + i + '-' + (h.textContent || '').trim().toLowerCase().replace(/[^a-z0-9]+/g, '-');
          }
          var a = doc.createElement('a');
          a.href = '#' + h.id;
          a.innerText = (h.textContent || '').replace(/#/g, '').trim();
          if (h.tagName.toLowerCase() === 'h3') a.className = 'toc-h3';
          tocContainer.appendChild(a);
        });
        if ('IntersectionObserver' in root) {
          var obs = new root.IntersectionObserver(function (entries) {
            entries.forEach(function (entry) {
              if (!entry.isIntersecting) return;
              var id = entry.target.id;
              qsa(tocContainer, 'a').forEach(function (link) {
                link.classList.toggle('active', link.getAttribute('href') === '#' + id);
              });
            });
          }, { rootMargin: '0px 0px -70% 0px' });
          headings.forEach(function (h) { obs.observe(h); });
        }
      }
    }
  };