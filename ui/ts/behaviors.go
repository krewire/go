package ts

type behaviorSpec struct {
	name     string
	triggers []string
	body     string
}

var behaviorRegistry = []behaviorSpec{
	{
		name:     "toggle",
		triggers: []string{"toggle", "target", "navbar", "hamburger"},
		body: `  function toggleTarget(trigger) {
    var sel = trigger.getAttribute('data-' + P + 'toggle') || trigger.getAttribute(P + 'toggle');
    if (!sel) return;
    var targets = sel.charAt(0) === '#' || sel.charAt(0) === '.'
      ? root.document.querySelectorAll(sel)
      : [root.document.getElementById(sel)].filter(Boolean);
    targets.forEach(function (el) {
      var isHidden = el.classList.contains(P + 'hidden') || el.classList.contains('hidden') || el.getAttribute('data-state') === 'closed';
      if (isHidden) {
        el.classList.remove(P + 'hidden', 'hidden');
        el.setAttribute('data-state', 'open');
        trigger.setAttribute('aria-expanded', 'true');
      } else {
        el.classList.add(P + 'hidden');
        el.setAttribute('data-state', 'closed');
        trigger.setAttribute('aria-expanded', 'false');
      }
    });
  }
  behaviors.toggle = function (scope) {
    qsa(scope, '[data-' + P + 'toggle], [' + P + 'toggle]').forEach(function (btn) {
      if (bound(btn, 'toggle')) return;
      btn.addEventListener('click', function () { toggleTarget(btn); });
    });
  };
  api.toggle = function (elOrSel) {
    var el = typeof elOrSel === 'string' ? root.document.querySelector(elOrSel) : elOrSel;
    if (el) toggleTarget(el);
  };`,
	},
	{
		name:     "dismiss",
		triggers: []string{"dismiss", "alert", "toast"},
		body: `  behaviors.dismiss = function (scope) {
    qsa(scope, '[data-' + P + 'dismiss], [' + P + 'dismiss]').forEach(function (btn) {
      if (bound(btn, 'dismiss')) return;
      btn.addEventListener('click', function () {
        var sel = btn.getAttribute('data-' + P + 'dismiss') || btn.getAttribute(P + 'dismiss');
        var target = sel && sel !== 'true'
          ? (root.document.querySelector(sel) || btn.closest(sel))
          : btn.closest('.alert, .toast, [data-' + P + 'alert], [data-' + P + 'toast]');
        if (target) {
          target.setAttribute('data-state', 'closed');
          target.classList.add(P + 'hidden');
        }
      });
    });
  };`,
	},
	{
		name:     "copy",
		triggers: []string{"copy", "terminal", "code-window"},
		body: `  function copyText(text, btn) {
    var done = function () {
      if (!btn) return;
      var orig = btn.getAttribute('data-' + P + 'copy-label') || btn.textContent;
      btn.setAttribute('data-' + P + 'copy-label', orig);
      btn.setAttribute('data-copied', 'true');
      btn.textContent = btn.getAttribute('data-' + P + 'copied-text') || 'Copied';
      root.setTimeout(function () {
        btn.removeAttribute('data-copied');
        btn.textContent = orig;
      }, 1600);
    };
    if (root.navigator && root.navigator.clipboard && root.navigator.clipboard.writeText) {
      root.navigator.clipboard.writeText(text).then(done).catch(function () {});
    } else {
      var ta = root.document.createElement('textarea');
      ta.value = text;
      ta.style.position = 'fixed';
      ta.style.opacity = '0';
      root.document.body.appendChild(ta);
      ta.select();
      try { root.document.execCommand('copy'); done(); } catch (e) {}
      root.document.body.removeChild(ta);
    }
  }
  behaviors.copy = function (scope) {
    qsa(scope, '[data-' + P + 'copy], [' + P + 'copy]').forEach(function (btn) {
      if (bound(btn, 'copy')) return;
      btn.addEventListener('click', function () {
        var val = btn.getAttribute('data-' + P + 'copy') || btn.getAttribute(P + 'copy');
        var target = val && (val.charAt(0) === '#' || val.charAt(0) === '.') ? root.document.querySelector(val) : null;
        copyText(target ? target.textContent.trim() : val, btn);
      });
    });
  };
  api.copy = function (text) { copyText(text, null); };`,
	},
	{
		name:     "tabs",
		triggers: []string{"tabs", "tab"},
		body: `  behaviors.tabs = function (scope) {
    qsa(scope, '[data-' + P + 'tabs], [' + P + 'tabs]').forEach(function (group) {
      if (bound(group, 'tabs')) return;
      var tabs = qsa(group, '[data-' + P + 'tab], [' + P + 'tab]');
      function activate(tab) {
        var targetId = tab.getAttribute('data-' + P + 'tab') || tab.getAttribute(P + 'tab');
        tabs.forEach(function (t) {
          var active = t === tab;
          t.setAttribute('aria-selected', active ? 'true' : 'false');
          t.setAttribute('data-state', active ? 'active' : 'inactive');
          var pid = t.getAttribute('data-' + P + 'tab') || t.getAttribute(P + 'tab');
          var panel = pid ? root.document.getElementById(pid) : null;
          if (panel) {
            panel.hidden = !active;
            panel.setAttribute('data-state', active ? 'open' : 'closed');
          }
        });
        if (targetId) {
          var el = root.document.getElementById(targetId);
          if (el) el.hidden = false;
        }
      }
      tabs.forEach(function (t, idx) {
        t.addEventListener('click', function () { activate(t); });
        t.addEventListener('keydown', function (e) {
          if (e.key === 'ArrowRight') { e.preventDefault(); var n = tabs[(idx + 1) % tabs.length]; n.focus(); activate(n); }
          if (e.key === 'ArrowLeft') { e.preventDefault(); var p = tabs[(idx - 1 + tabs.length) % tabs.length]; p.focus(); activate(p); }
        });
      });
    });
  };`,
	},
	{
		name:     "modal",
		triggers: []string{"modal", "modal-open", "modal-close"},
		body: `  function setModal(id, open) {
    var el = typeof id === 'string' ? root.document.getElementById(id) : id;
    if (!el) return;
    el.setAttribute('data-state', open ? 'open' : 'closed');
    el.setAttribute('aria-hidden', open ? 'false' : 'true');
    if (open) el.classList.remove(P + 'hidden', 'hidden');
    else el.classList.add(P + 'hidden');
  }
  behaviors.modal = function (scope) {
    qsa(scope, '[data-' + P + 'modal-open], [' + P + 'modal-open]').forEach(function (btn) {
      if (bound(btn, 'modal-open')) return;
      btn.addEventListener('click', function () { setModal(btn.getAttribute('data-' + P + 'modal-open') || btn.getAttribute(P + 'modal-open'), true); });
    });
    qsa(scope, '[data-' + P + 'modal-close], [' + P + 'modal-close]').forEach(function (btn) {
      if (bound(btn, 'modal-close')) return;
      btn.addEventListener('click', function () {
        var id = btn.getAttribute('data-' + P + 'modal-close') || btn.getAttribute(P + 'modal-close');
        setModal(id && id !== 'true' ? id : btn.closest('[data-' + P + 'modal], [' + P + 'modal], .modal'), false);
      });
    });
    qsa(scope, '[data-' + P + 'modal], [' + P + 'modal]').forEach(function (m) {
      if (bound(m, 'modal')) return;
      m.addEventListener('click', function (e) { if (e.target === m) setModal(m, false); });
    });
    if (!root.__kuiEscModal) {
      root.__kuiEscModal = true;
      root.document.addEventListener('keydown', function (e) {
        if (e.key === 'Escape') {
          qsa(root.document, '[data-' + P + 'modal][data-state="open"], [' + P + 'modal][data-state="open"]').forEach(function (m) { setModal(m, false); });
        }
      });
    }
  };
  api.openModal = function (id) { setModal(id, true); };
  api.closeModal = function (id) { setModal(id, false); };`,
	},
	{
		name:     "drawer",
		triggers: []string{"drawer", "drawer-open", "drawer-close", "drawer-toggle", "navbar", "hamburger"},
		body: `  function setDrawer(el, open) {
    if (typeof el === 'string') el = root.document.getElementById(el);
    if (!el) return;
    el.setAttribute('data-state', open ? 'open' : 'closed');
    el.classList.toggle('drawer-open', open);
    el.classList.toggle('open', open);
    if (el.id) {
      var bd = root.document.getElementById(el.id + '-backdrop') || root.document.querySelector('[data-' + P + 'drawer-backdrop="' + el.id + '"]');
      if (bd) {
        bd.classList.toggle('drawer-open', open);
        bd.classList.toggle('open', open);
      }
      qsa(root.document, '[data-' + P + 'drawer-toggle="' + el.id + '"], [data-' + P + 'drawer-open="' + el.id + '"]').forEach(function (t) {
        t.setAttribute('aria-expanded', open ? 'true' : 'false');
      });
    }
  }
  behaviors.drawer = function (scope) {
    qsa(scope, '[data-' + P + 'drawer-open], [' + P + 'drawer-open]').forEach(function (btn) {
      if (bound(btn, 'drawer-open')) return;
      btn.addEventListener('click', function () { setDrawer(btn.getAttribute('data-' + P + 'drawer-open') || btn.getAttribute(P + 'drawer-open'), true); });
    });
    qsa(scope, '[data-' + P + 'drawer-toggle], [' + P + 'drawer-toggle]').forEach(function (btn) {
      if (bound(btn, 'drawer-toggle')) return;
      btn.addEventListener('click', function () {
        var id = btn.getAttribute('data-' + P + 'drawer-toggle') || btn.getAttribute(P + 'drawer-toggle');
        var el = id ? root.document.getElementById(id) : null;
        if (el) setDrawer(el, !(el.classList.contains('drawer-open') || el.classList.contains('open')));
      });
    });
    qsa(scope, '[data-' + P + 'drawer-close], [' + P + 'drawer-close]').forEach(function (btn) {
      if (bound(btn, 'drawer-close')) return;
      btn.addEventListener('click', function () {
        var id = btn.getAttribute('data-' + P + 'drawer-close') || btn.getAttribute(P + 'drawer-close');
        setDrawer(id && id !== 'true' ? id : btn.closest('[data-' + P + 'drawer], [' + P + 'drawer], .drawer'), false);
      });
    });
    qsa(scope, '[data-' + P + 'drawer] a, .drawer a').forEach(function (a) {
      if (bound(a, 'drawer-link')) return;
      a.addEventListener('click', function () {
        var d = a.closest('[data-' + P + 'drawer], [' + P + 'drawer], .drawer');
        if (d) setDrawer(d, false);
      });
    });
    if (!root.__kuiEscDrawer) {
      root.__kuiEscDrawer = true;
      root.document.addEventListener('keydown', function (e) {
        if (e.key === 'Escape') {
          qsa(root.document, '[data-' + P + 'drawer].drawer-open, .drawer.drawer-open').forEach(function (d) { setDrawer(d, false); });
        }
      });
    }
  };
  api.openDrawer = function (id) { setDrawer(id, true); };
  api.closeDrawer = function (id) { setDrawer(id, false); };
  api.toggleDrawer = function (id) {
    var el = typeof id === 'string' ? root.document.getElementById(id) : id;
    if (el) setDrawer(el, !(el.classList.contains('drawer-open') || el.classList.contains('open')));
  };`,
	},
	{
		name:     "dropdown",
		triggers: []string{"dropdown", "dropdown-trigger", "dropdown-menu"},
		body: `  behaviors.dropdown = function (scope) {
    function setDropdown(dd, open) {
      var trigger = dd.querySelector('[data-' + P + 'dropdown-trigger], [' + P + 'dropdown-trigger]');
      var menu = dd.querySelector('[data-' + P + 'dropdown-menu], [' + P + 'dropdown-menu]');
      if (!trigger || !menu) return;
      menu.setAttribute('data-state', open ? 'open' : 'closed');
      menu.classList.toggle(P + 'hidden', !open);
      trigger.setAttribute('aria-expanded', open ? 'true' : 'false');
    }
    qsa(scope, '[data-' + P + 'dropdown], [' + P + 'dropdown]').forEach(function (dd) {
      if (bound(dd, 'dropdown')) return;
      var trigger = dd.querySelector('[data-' + P + 'dropdown-trigger], [' + P + 'dropdown-trigger]');
      var menu = dd.querySelector('[data-' + P + 'dropdown-menu], [' + P + 'dropdown-menu]');
      if (!trigger || !menu) return;
      trigger.addEventListener('click', function (e) {
        e.stopPropagation();
        setDropdown(dd, menu.getAttribute('data-state') !== 'open');
      });
      trigger.addEventListener('keydown', function (e) {
        if (e.key === 'Enter' || e.key === ' ') {
          e.preventDefault();
          setDropdown(dd, menu.getAttribute('data-state') !== 'open');
        } else if (e.key === 'Escape') {
          setDropdown(dd, false);
        }
      });
    });
    if (!root.__kuiDropdownDoc) {
      root.__kuiDropdownDoc = true;
      root.document.addEventListener('click', function () {
        qsa(root.document, '[data-' + P + 'dropdown-menu][data-state="open"], [' + P + 'dropdown-menu][data-state="open"]').forEach(function (m) {
          m.setAttribute('data-state', 'closed');
          m.classList.add(P + 'hidden');
        });
      });
      root.document.addEventListener('keydown', function (e) {
        if (e.key === 'Escape') {
          qsa(root.document, '[data-' + P + 'dropdown-menu][data-state="open"], [' + P + 'dropdown-menu][data-state="open"]').forEach(function (m) {
            m.setAttribute('data-state', 'closed');
            m.classList.add(P + 'hidden');
          });
        }
      });
    }
  };`,
	},
	{
		name:     "toast",
		triggers: []string{"toast", "toaster", "toast-trigger"},
		body: `  function ensureToaster() {
    var box = root.document.querySelector('[data-' + P + 'toaster], .kui-toaster');
    if (!box) {
      box = root.document.createElement('div');
      box.className = 'kui-toaster';
      box.setAttribute('role', 'status');
      box.setAttribute('aria-live', 'polite');
      root.document.body.appendChild(box);
    }
    return box;
  }
  api.toast = function (message, opts) {
    opts = opts || {};
    var variant = opts.variant || 'info';
    var duration = typeof opts.duration === 'number' ? opts.duration : 3600;
    var box = ensureToaster();
    var item = root.document.createElement('div');
    item.className = 'kui-toast-item kui-toast-item-' + variant;
    var text = root.document.createElement('span');
    text.textContent = String(message);
    item.appendChild(text);
    var closeBtn = root.document.createElement('button');
    closeBtn.type = 'button';
    closeBtn.setAttribute('aria-label', 'Dismiss notification');
    closeBtn.className = 'kui-copy-btn';
    closeBtn.textContent = '×';
    closeBtn.addEventListener('click', function () { item.remove(); });
    item.appendChild(closeBtn);
    box.appendChild(item);
    if (duration > 0) {
      root.setTimeout(function () { if (item.parentNode) item.remove(); }, duration);
    }
    return item;
  };
  behaviors.toast = function (scope) {
    qsa(scope, '[data-' + P + 'toast-trigger]').forEach(function (btn) {
      if (bound(btn, 'toast-trigger')) return;
      btn.addEventListener('click', function () {
        var msg = btn.getAttribute('data-' + P + 'toast-trigger') || 'Done';
        var variant = btn.getAttribute('data-' + P + 'toast-variant') || 'info';
        api.toast(msg, { variant: variant });
      });
    });
  };`,
	},
	{
		name:     "command-palette",
		triggers: []string{"command-palette", "command-backdrop", "search-trigger", "cmd-k"},
		body: `  behaviors['command-palette'] = function (scope) {
    var doc = root.document;
    var palette = doc.querySelector('[data-' + P + 'command-palette], .kui-command-backdrop');
    if (!palette) return;
    function setPalette(open) {
      palette.hidden = !open;
      palette.classList.toggle(P + 'hidden', !open);
      palette.setAttribute('data-state', open ? 'open' : 'closed');
      if (open) {
        var inp = palette.querySelector('input');
        if (inp) root.setTimeout(function () { inp.focus(); inp.select(); }, 20);
      }
    }
    qsa(scope, '[data-' + P + 'command-open], [data-' + P + 'search-trigger]').forEach(function (btn) {
      if (bound(btn, 'command-open')) return;
      btn.addEventListener('click', function (e) { e.preventDefault(); setPalette(true); });
    });
    if (!bound(palette, 'command-palette')) {
      palette.addEventListener('click', function (e) {
        if (e.target === palette) setPalette(false);
      });
      var inp = palette.querySelector('input');
      if (inp) {
        inp.addEventListener('input', function () {
          var q = inp.value.trim().toLowerCase();
          qsa(palette, '.kui-command-item').forEach(function (item) {
            var match = !q || (item.textContent || '').toLowerCase().indexOf(q) !== -1;
            item.style.display = match ? '' : 'none';
          });
        });
      }
    }
    if (!doc.__kuiCmdKBound) {
      doc.__kuiCmdKBound = true;
      doc.addEventListener('keydown', function (e) {
        if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
          e.preventDefault();
          setPalette(palette.hidden || palette.classList.contains(P + 'hidden'));
        } else if (e.key === 'Escape' && !palette.hidden) {
          setPalette(false);
        }
      });
    }
  };`,
	},
	{
		name:     "collapse",
		triggers: []string{"collapse", "accordion"},
		body: `  behaviors.collapse = function (scope) {
    qsa(scope, '[data-' + P + 'collapse], [' + P + 'collapse]').forEach(function (btn) {
      if (bound(btn, 'collapse')) return;
      btn.addEventListener('click', function () {
        var target = root.document.querySelector(btn.getAttribute('data-' + P + 'collapse') || btn.getAttribute(P + 'collapse'));
        if (!target) return;
        var open = target.getAttribute('data-state') !== 'open';
        target.setAttribute('data-state', open ? 'open' : 'closed');
        target.classList.toggle(P + 'hidden', !open);
        btn.setAttribute('aria-expanded', open ? 'true' : 'false');
      });
    });
  };`,
	},
	{
		name:     "theme",
		triggers: []string{"theme-toggle", "kui-theme-toggle", "theme-switch"},
		body: `  function setTheme(mode) {
    var html = root.document.documentElement;
    var dark = mode === 'dark';
    html.setAttribute('data-theme', dark ? 'dark' : 'light');
    html.classList.toggle('dark', dark);
    try { root.localStorage.setItem(P + 'theme', dark ? 'dark' : 'light'); } catch (e) {}
  }
  behaviors.theme = function (scope) {
    qsa(scope, '[data-' + P + 'theme-toggle], [' + P + 'theme-toggle]').forEach(function (btn) {
      if (bound(btn, 'theme')) return;
      btn.addEventListener('click', function () {
        var isDark = root.document.documentElement.classList.contains('dark') || root.document.documentElement.getAttribute('data-theme') === 'dark';
        setTheme(isDark ? 'light' : 'dark');
      });
    });
  };
  api.setTheme = setTheme;`,
	},
	{
		name:     "sidebar",
		triggers: []string{"sidebar-toggle", "kui-sidebar-toggle", "site-sidebar"},
		body: `  behaviors.sidebar = function (scope) {
    var html = root.document.documentElement;
    qsa(scope, '[data-' + P + 'sidebar-toggle], [' + P + 'sidebar-toggle]').forEach(function (btn) {
      if (bound(btn, 'sidebar')) return;
      btn.addEventListener('click', function () {
        if (root.innerWidth < 1024) {
          html.classList.toggle('sidebar-open');
        } else {
          html.classList.toggle('sidebar-collapsed');
        }
      });
    });
    var closeBtn = root.document.getElementById('site-sidebar-close');
    if (closeBtn && !bound(closeBtn, 'sidebar-close')) {
      closeBtn.addEventListener('click', function () { html.classList.remove('sidebar-open'); });
    }
    var overlay = root.document.getElementById('site-sidebar-overlay');
    if (overlay && !bound(overlay, 'sidebar-overlay')) {
      overlay.addEventListener('click', function () { html.classList.remove('sidebar-open'); });
    }
  };`,
	},
	{
		name:     "lang",
		triggers: []string{"lang-toggle", "kui-lang-toggle", "lang-switch"},
		body: `  behaviors.lang = function (scope) {
    qsa(scope, '[data-' + P + 'lang-toggle], [' + P + 'lang-toggle]').forEach(function (btn) {
      if (bound(btn, 'lang')) return;
      btn.addEventListener('click', function () {
        var html = root.document.documentElement;
        var next = (html.lang || 'en').toLowerCase() === 'en' ? 'id' : 'en';
        html.lang = next;
        try { root.localStorage.setItem(P + 'lang', next); } catch (e) {}
        qsa(root.document, '.lang-code').forEach(function (el) { el.textContent = next.toUpperCase(); });
      });
    });
  };`,
	},
	{
		name:     "transition",
		triggers: []string{"transition", "enter", "leave"},
		body: `  function splitClasses(s) {
    return (s || '').trim().split(/\s+/).filter(Boolean);
  }
  function runTransition(el, phase, opts) {
    if (!el) return Promise.resolve();
    opts = opts || {};
    var duration = Number(opts.duration || el.getAttribute('data-' + P + 'duration') || 260);
    var baseCls = splitClasses(opts.base || el.getAttribute('data-' + P + phase) || (P + phase));
    var fromCls = splitClasses(opts.from || el.getAttribute('data-' + P + phase + '-from') || (P + phase + '-from'));
    var toCls = splitClasses(opts.to || el.getAttribute('data-' + P + phase + '-to') || (P + phase + '-to'));
    if (phase === 'enter') {
      el.classList.remove(P + 'hidden', 'hidden');
      if (el.style.display === 'none') el.style.display = '';
    }
    baseCls.concat(fromCls).forEach(function (c) { el.classList.add(c); });
    void el.offsetWidth;
    return new Promise(function (resolve) {
      root.requestAnimationFrame(function () {
        fromCls.forEach(function (c) { el.classList.remove(c); });
        toCls.forEach(function (c) { el.classList.add(c); });
        var done = false;
        function finish() {
          if (done) return;
          done = true;
          baseCls.concat(toCls).forEach(function (c) { el.classList.remove(c); });
          if (phase === 'leave') el.classList.add(P + 'hidden');
          if (opts.onDone) opts.onDone(el);
          resolve(el);
        }
        el.addEventListener('transitionend', finish, { once: true });
        root.setTimeout(finish, duration + 40);
      });
    });
  }
  behaviors.transition = function () {};
  api.enter = function (el, opts) {
    var node = typeof el === 'string' ? root.document.querySelector(el) : el;
    return runTransition(node, 'enter', opts);
  };
  api.leave = function (el, opts) {
    var node = typeof el === 'string' ? root.document.querySelector(el) : el;
    return runTransition(node, 'leave', opts);
  };`,
	},
	{
		name:     "reveal",
		triggers: []string{"reveal", "animate-on-scroll"},
		body: `  behaviors.reveal = function (scope) {
    var items = qsa(scope, '[data-' + P + 'reveal], [' + P + 'reveal]');
    if (!items.length) return;
    var reduced = root.matchMedia && root.matchMedia('(prefers-reduced-motion: reduce)').matches;
    function showEl(el) {
      var delay = Number(el.getAttribute('data-' + P + 'delay') || el.getAttribute(P + 'delay') || 0);
      if (delay > 0 && !reduced) {
        el.style.transitionDelay = delay + 'ms';
      }
      el.classList.remove(P + 'reveal-out');
      el.classList.add(P + 'reveal-in');
      el.setAttribute('data-state', 'entered');
    }
    function hideEl(el) {
      el.style.transitionDelay = '0ms';
      el.classList.remove(P + 'reveal-in');
      el.classList.add(P + 'reveal-out');
      el.setAttribute('data-state', 'left');
    }
    if (reduced || !('IntersectionObserver' in root)) {
      items.forEach(showEl);
      return;
    }
    if (!root.__kuiRevealObs) {
      root.__kuiRevealObs = new root.IntersectionObserver(function (entries) {
        entries.forEach(function (entry) {
          var el = entry.target;
          var once = (el.getAttribute('data-' + P + 'once') || el.getAttribute(P + 'once') || 'true') !== 'false';
          if (entry.isIntersecting) {
            showEl(el);
            if (once) root.__kuiRevealObs.unobserve(el);
          } else if (!once && el.getAttribute('data-state') === 'entered') {
            hideEl(el);
          }
        });
      }, { threshold: 0.08, rootMargin: '0px 0px -32px 0px' });
    }
    items.forEach(function (el) {
      if (bound(el, 'reveal')) return;
      var rect = el.getBoundingClientRect();
      if (rect.top < (root.innerHeight || 800) * 0.96 && rect.bottom > 0) {
        showEl(el);
        var once = (el.getAttribute('data-' + P + 'once') || el.getAttribute(P + 'once') || 'true') !== 'false';
        if (!once) root.__kuiRevealObs.observe(el);
      } else {
        root.__kuiRevealObs.observe(el);
      }
    });
  };`,
	},
	{
		name:     "learning-progress",
		triggers: []string{"learning-progress", "progress-toggle", "reading-progress"},
		body: `  behaviors['learning-progress'] = function (scope) {
    var doc = root.document;
    var lpRoot = doc.querySelector('[data-' + P + 'learning-progress], #learning-progress');
    if (lpRoot && !bound(lpRoot, 'learning-progress')) {
      var lpKey = lpRoot.getAttribute('data-progress-key') || 'krewire-book-progress:/';
      var lpTotal = parseInt(lpRoot.getAttribute('data-total-steps') || '0', 10);
      var lpCount = doc.getElementById('learning-progress-count');
      var lpPct = doc.getElementById('learning-progress-pct');
      var lpFill = doc.getElementById('learning-progress-fill');
      var lpBar = doc.getElementById('learning-progress-bar');
      var lpResume = doc.getElementById('learning-progress-resume');
      var isId = (doc.documentElement.lang || '').toLowerCase() === 'id';

      function loadProgress() {
        try {
          var raw = root.localStorage.getItem(lpKey);
          var parsed = raw ? JSON.parse(raw) : {};
          return {
            completed: (parsed && parsed.completed && typeof parsed.completed === 'object') ? parsed.completed : {},
            lastRead: (parsed && parsed.lastRead && typeof parsed.lastRead === 'object') ? parsed.lastRead : null,
            streak: (parsed && typeof parsed.streak === 'number') ? parsed.streak : 0,
            lastDay: (parsed && typeof parsed.lastDay === 'string') ? parsed.lastDay : ''
          };
        } catch (_) {
          return { completed: {}, lastRead: null, streak: 0, lastDay: '' };
        }
      }

      function todayKey() {
        var d = new Date();
        return d.getFullYear() + '-' + String(d.getMonth() + 1).padStart(2, '0') + '-' + String(d.getDate()).padStart(2, '0');
      }

      function bumpStreak(state) {
        var today = todayKey();
        if (state.lastDay === today) {
          if (state.streak < 1) state.streak = 1;
          return;
        }
        if (state.lastDay) {
          var prev = new Date(state.lastDay + 'T00:00:00');
          var cur = new Date(today + 'T00:00:00');
          var diffDays = Math.round((cur - prev) / 86400000);
          state.streak = diffDays === 1 ? (state.streak + 1) : 1;
        } else {
          state.streak = 1;
        }
        state.lastDay = today;
      }

      function saveProgress(state) {
        try { root.localStorage.setItem(lpKey, JSON.stringify(state)); } catch (_) {}
      }

      function syncProgressUI() {
        var state = loadProgress();
        var completedMap = state.completed || {};
        var done = 0;
        qsa(doc, '#sidebar-toc a[href]').forEach(function (a) {
          var href = a.getAttribute('href');
          var isDone = !!completedMap[href];
          a.classList.toggle('is-completed', isDone);
          if (isDone) done++;
        });
        var total = lpTotal > 0 ? lpTotal : qsa(doc, '#sidebar-toc a[href]').length;
        if (done > total && total > 0) done = total;
        var pct = total > 0 ? Math.round((done / total) * 100) : 0;
        if (lpCount) lpCount.textContent = done + '/' + total;
        if (lpPct) lpPct.textContent = pct + '%';
        if (lpFill) lpFill.style.width = pct + '%';
        if (lpBar) lpBar.setAttribute('aria-valuenow', String(pct));

        qsa(doc, '[data-' + P + 'progress-toggle], [data-progress-toggle]').forEach(function (btn) {
          var path = btn.getAttribute('data-' + P + 'progress-toggle') || btn.getAttribute('data-progress-toggle');
          var active = !!completedMap[path];
          btn.classList.toggle('is-completed', active);
          btn.setAttribute('aria-pressed', active ? 'true' : 'false');
          var icon = btn.querySelector('.check-icon');
          var label = btn.querySelector('.label-text');
          if (icon) icon.textContent = active ? '✓' : '○';
          if (label) label.textContent = active ? (isId ? 'Selesai' : 'Completed') : (isId ? 'Tandai selesai' : 'Mark as completed');
        });

        if (lpResume && state.lastRead && state.lastRead.href && state.lastRead.href !== root.location.pathname) {
          lpResume.style.display = 'flex';
          lpResume.innerHTML = '';
          var link = doc.createElement('a');
          link.className = 'lp-resume-link';
          link.href = state.lastRead.href;
          link.textContent = (isId ? 'Lanjutkan: ' : 'Resume: ') + (state.lastRead.title || state.lastRead.href) + ' →';
          lpResume.appendChild(link);
        } else if (lpResume) {
          lpResume.style.display = 'none';
        }

        var chaptersDone = 0;
        qsa(doc, '#sidebar-toc > [data-group]').forEach(function (g) {
          var subs = qsa(g, 'a[href]');
          var gDone = 0;
          subs.forEach(function (a) {
            if (completedMap[a.getAttribute('href')]) gDone++;
          });
          if (subs.length > 0 && gDone === subs.length) chaptersDone++;
          var row = g.querySelector('.toc-parent-row');
          if (row && subs.length > 0) {
            var badge = row.querySelector('.toc-group-count');
            if (!badge) {
              badge = doc.createElement('span');
              badge.className = 'toc-group-count';
              var toggleBtn = row.querySelector('.toc-toggle');
              row.insertBefore(badge, toggleBtn || null);
            }
            badge.textContent = gDone + '/' + subs.length;
          }
        });

        var badgesEl = lpRoot.querySelector('.lp-badges');
        if (!badgesEl) {
          badgesEl = doc.createElement('div');
          badgesEl.className = 'lp-badges';
          lpRoot.appendChild(badgesEl);
        }
        badgesEl.innerHTML = '';
        if (state.streak > 0) {
          var sBadge = doc.createElement('span');
          sBadge.className = 'lp-badge';
          sBadge.textContent = '🔥 ' + state.streak + (isId ? ' hari' : 'd streak');
          badgesEl.appendChild(sBadge);
        }
        if (chaptersDone > 0) {
          var cBadge = doc.createElement('span');
          cBadge.className = 'lp-badge';
          cBadge.textContent = '★ ' + chaptersDone + (isId ? ' bab tuntas' : ' ch mastered');
          badgesEl.appendChild(cBadge);
        }
      }

      var firstToggle = doc.querySelector('[data-' + P + 'progress-toggle], [data-progress-toggle]');
      if (firstToggle) {
        var st = loadProgress();
        st.lastRead = {
          href: firstToggle.getAttribute('data-' + P + 'progress-toggle') || firstToggle.getAttribute('data-progress-toggle') || root.location.pathname,
          title: firstToggle.getAttribute('data-progress-title') || doc.title
        };
        saveProgress(st);
      }

      qsa(doc, '[data-' + P + 'progress-toggle], [data-progress-toggle]').forEach(function (btn) {
        if (bound(btn, 'progress-toggle')) return;
        btn.addEventListener('click', function () {
          var path = btn.getAttribute('data-' + P + 'progress-toggle') || btn.getAttribute('data-progress-toggle');
          if (!path) return;
          var st = loadProgress();
          if (st.completed[path]) {
            delete st.completed[path];
          } else {
            st.completed[path] = true;
            bumpStreak(st);
          }
          saveProgress(st);
          syncProgressUI();
        });
      });

      qsa(doc, '[data-' + P + 'complete-next]').forEach(function (nextLink) {
        if (bound(nextLink, 'complete-next')) return;
        nextLink.addEventListener('click', function () {
          var path = nextLink.getAttribute('data-' + P + 'complete-next');
          if (!path) return;
          var st = loadProgress();
          st.completed[path] = true;
          bumpStreak(st);
          saveProgress(st);
        });
      });

      syncProgressUI();
    }

    var sectionLinks = qsa(doc, '.lg-section-link[data-section-id]');
    if (sectionLinks.length > 0 && !doc._kuiSectionsBound) {
      doc._kuiSectionsBound = true;
      var readMap = {};
      var secCounter = doc.querySelector('[data-' + P + 'section-counter], #lg-section-counter');
      function updateActiveSection() {
        var activeId = sectionLinks[0].getAttribute('data-section-id');
        var readCount = 0;
        for (var i = 0; i < sectionLinks.length; i++) {
          var id = sectionLinks[i].getAttribute('data-section-id');
          var h = doc.getElementById(id);
          if (h && h.getBoundingClientRect().top <= 160) {
            activeId = id;
            readMap[id] = true;
          }
          if (readMap[id]) readCount++;
        }
        sectionLinks.forEach(function (a) {
          var id = a.getAttribute('data-section-id');
          a.classList.toggle('is-active', id === activeId);
          a.classList.toggle('is-read', !!readMap[id]);
        });
        if (secCounter) {
          secCounter.textContent = readCount + '/' + sectionLinks.length;
        }
      }
      root.addEventListener('scroll', updateActiveSection, { passive: true });
      updateActiveSection();
    }

    var readFill = doc.querySelector('[data-' + P + 'reading-progress], #reading-progress-fill');
    var articleEl = doc.querySelector('article.chapter');
    if (readFill && articleEl && !bound(readFill, 'reading-progress')) {
      function updateReadBar() {
        var rect = articleEl.getBoundingClientRect();
        var total = articleEl.offsetHeight - root.innerHeight;
        var pct = total <= 0 ? 100 : Math.min(100, Math.max(0, ((-rect.top) / total) * 100));
        readFill.style.width = pct.toFixed(1) + '%';
      }
      root.addEventListener('scroll', updateReadBar, { passive: true });
      updateReadBar();
    }
  };`,
	},
	{
		name:     "password-toggle",
		triggers: []string{"toggle-password", "password-toggle", "PasswordInput"},
		body: `  behaviors['password-toggle'] = function (scope) {
    qsa(scope, '[data-' + P + 'toggle-password]').forEach(function (btn) {
      if (bound(btn, 'password-toggle')) return;
      btn.addEventListener('click', function () {
        var wrap = btn.closest('.kui-password-wrap');
        var inp = wrap ? wrap.querySelector('input') : null;
        if (!inp) return;
        var show = inp.type === 'password';
        inp.type = show ? 'text' : 'password';
        btn.setAttribute('aria-pressed', show ? 'true' : 'false');
      });
    });
  };`,
	},
	{
		name:     "fx",
		triggers: []string{"fx", "card", "stat-card", "metric-card", "glow-card", "chapter-card", "learning-guide", "btn-primary", "btn-secondary", "btn-cyber", "navbar", "topbar", "reveal"},
		body: `  behaviors.fx = function (scope) {
    var doc = root.document;
    if (!doc || root.__kuiFxBound) return;
    root.__kuiFxBound = true;
    ` + tsEffectsInline() + `
    if (typeof initVisualEffects === 'function') {
      api.disposeFx = initVisualEffects(doc, { prefix: P });
    }
  };`,
	},
	{
		name:     "reader",
		triggers: []string{"reader", "sidebar", "toc", "toc-search", "docs-layout", "chapter", "theme-toggle", "rightRailTOC", "docContent", "lang-switch"},
		body: `  behaviors.reader = function (scope) {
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

    qsa(doc, '[data-theme-toggle], .theme-toggle').forEach(function (btn) {
      if (bound(btn, 'reader-theme')) return;
      btn.addEventListener('click', function () {
        if (root.krewireTheme && typeof root.krewireTheme.toggle === 'function') {
          root.krewireTheme.toggle();
          return;
        }
        var cur = doc.documentElement.getAttribute('data-theme') || 'dark';
        var next = cur === 'dark' ? 'light' : 'dark';
        doc.documentElement.setAttribute('data-theme', next);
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
  };`,
	},
}
