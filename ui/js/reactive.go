package js

// reactiveCoreJS is the Proxy-based reactive engine (Alpine-inspired) parameterized
// by P (the scoped prefix, e.g. "kui-").
const reactiveCoreJS = `
  var stores = {};
  var dataFactories = {};
  var activeEffect = null;
  var effectStack = [];
  var pendingFlush = false;
  var queuedEffects = new Set();

  function flushEffects() {
    pendingFlush = false;
    var list = Array.from(queuedEffects);
    queuedEffects.clear();
    for (var i = 0; i < list.length; i++) list[i]();
  }

  function scheduleEffect(fn) {
    queuedEffects.add(fn);
    if (!pendingFlush) {
      pendingFlush = true;
      Promise.resolve().then(flushEffects);
    }
  }

  function createEffect(fn) {
    function runner() {
      if (effectStack.indexOf(runner) !== -1) return;
      try {
        effectStack.push(runner);
        activeEffect = runner;
        return fn();
      } finally {
        effectStack.pop();
        activeEffect = effectStack.length ? effectStack[effectStack.length - 1] : null;
      }
    }
    runner();
    return runner;
  }

  function reactive(obj, onMutate) {
    if (!obj || typeof obj !== 'object') return obj;
    if (obj.__kuiProxy) return obj;
    var deps = new Map();
    var proxy = new Proxy(obj, {
      get: function (target, key, receiver) {
        if (key === '__kuiProxy') return true;
        if (key === '__kuiRaw') return target;
        if (activeEffect) {
          var set = deps.get(key);
          if (!set) { set = new Set(); deps.set(key, set); }
          set.add(activeEffect);
        }
        var val = Reflect.get(target, key, receiver);
        if (val && typeof val === 'object' && !(val instanceof root.Node) && !(val instanceof root.Date)) {
          return reactive(val, onMutate);
        }
        return val;
      },
      set: function (target, key, value, receiver) {
        var oldVal = target[key];
        var ok = Reflect.set(target, key, value, receiver);
        if (oldVal !== value) {
          var set = deps.get(key);
          if (set) set.forEach(function (ef) { scheduleEffect(ef); });
          if (onMutate) onMutate(key, value, oldVal);
        }
        return ok;
      }
    });
    return proxy;
  }

  function evalExpr(expr, scope, extra) {
    var keys = Object.keys(scope || {});
    var vals = keys.map(function (k) { return scope[k]; });
    if (extra) {
      Object.keys(extra).forEach(function (k) { keys.push(k); vals.push(extra[k]); });
    }
    try {
      var fn = new Function(keys.join(','), 'with(arguments[0] || {}){ return (' + expr + '); }');
      return fn.apply(scope, [scope].concat(vals));
    } catch (e) {
      try {
        var stmt = new Function(keys.join(','), 'with(arguments[0] || {}){ ' + expr + '; }');
        return stmt.apply(scope, [scope].concat(vals));
      } catch (err) {
        if (root.console && root.console.warn) root.console.warn('[KrewireJS] eval error:', expr, err);
      }
    }
  }

  function getAttr(el, name) {
    if (el.hasAttribute(P + name)) return el.getAttribute(P + name);
    if (el.hasAttribute('data-' + P + name)) return el.getAttribute('data-' + P + name);
    return null;
  }

  function hasAttr(el, name) {
    return el.hasAttribute(P + name) || el.hasAttribute('data-' + P + name);
  }

  function collectRefs(rootEl) {
    var refs = {};
    qsa(rootEl, '[' + P + 'ref], [data-' + P + 'ref]').forEach(function (el) {
      var name = getAttr(el, 'ref');
      if (name) refs[name] = el;
    });
    return refs;
  }

  function walkScope(el, scope) {
    if (!el || el.nodeType !== 1) return;
    if (el !== scope.__kuiRoot && hasAttr(el, 'data')) return; // nested scope handled separately
    if (hasAttr(el, 'cloak')) {
      el.removeAttribute(P + 'cloak');
      el.removeAttribute('data-' + P + 'cloak');
    }
    applyDirectives(el, scope);
    var child = el.firstElementChild;
    while (child) {
      var next = child.nextElementSibling;
      walkScope(child, scope);
      child = next;
    }
  }

  function initReactiveScope(el) {
    if (bound(el, 'scope')) return;
    var rawExpr = (getAttr(el, 'data') || '{}').trim();
    var baseObj = {};
    if (rawExpr && dataFactories[rawExpr]) {
      baseObj = dataFactories[rawExpr]();
    } else if (rawExpr) {
      baseObj = evalExpr(rawExpr, { $store: stores }) || {};
    }
    var watchers = {};
    var scope = reactive(baseObj, function (k, nv, ov) {
      if (watchers[k]) watchers[k].forEach(function (cb) { cb(nv, ov); });
    });
    scope.__kuiRoot = el;
    scope.$el = el;
    scope.$store = stores;
    scope.$refs = collectRefs(el);
    scope.$nextTick = function (cb) { Promise.resolve().then(cb); };
    scope.$dispatch = function (name, detail) {
      el.dispatchEvent(new root.CustomEvent(name, { detail: detail, bubbles: true, composed: true }));
    };
    scope.$watch = function (prop, cb) {
      if (!watchers[prop]) watchers[prop] = [];
      watchers[prop].push(cb);
    };
    el.__kuiScope = scope;

    var initExpr = getAttr(el, 'init');
    if (initExpr) evalExpr(initExpr, scope);
    walkScope(el, scope);
    if (typeof scope.init === 'function') scope.init();
  }

  api.store = function (name, val) {
    if (arguments.length === 1) return stores[name];
    stores[name] = reactive(val);
    return stores[name];
  };
  api.data = function (name, factory) {
    dataFactories[name] = factory;
  };
  api.reactive = reactive;
`

type directiveSpec struct {
	name     string
	triggers []string
	body     string
}

var directiveRegistry = []directiveSpec{
	{
		name:     "show",
		triggers: []string{"show", "kui-show"},
		body: `  directives.push(function (el, scope) {
    var expr = getAttr(el, 'show');
    if (expr === null) return;
    var initial = el.style.display === 'none' ? '' : el.style.display;
    createEffect(function () {
      var val = Boolean(evalExpr(expr, scope, { $el: el }));
      el.style.display = val ? initial : 'none';
    });
  });`,
	},
	{
		name:     "text",
		triggers: []string{"text", "kui-text"},
		body: `  directives.push(function (el, scope) {
    var expr = getAttr(el, 'text');
    if (expr === null) return;
    createEffect(function () {
      var val = evalExpr(expr, scope, { $el: el });
      el.textContent = val == null ? '' : String(val);
    });
  });`,
	},
	{
		name:     "html",
		triggers: []string{"html", "kui-html"},
		body: `  directives.push(function (el, scope) {
    var expr = getAttr(el, 'html');
    if (expr === null) return;
    createEffect(function () {
      var val = evalExpr(expr, scope, { $el: el });
      el.innerHTML = val == null ? '' : String(val);
    });
  });`,
	},
	{
		name:     "effect",
		triggers: []string{"effect", "kui-effect"},
		body: `  directives.push(function (el, scope) {
    var expr = getAttr(el, 'effect');
    if (expr === null) return;
    createEffect(function () {
      evalExpr(expr, scope, { $el: el });
    });
  });`,
	},
	{
		name:     "bind",
		triggers: []string{"bind", ":"},
		body: `  directives.push(function (el, scope) {
    Array.prototype.slice.call(el.attributes).forEach(function (attr) {
      var name = attr.name;
      var targetAttr = null;
      if (name.indexOf(P + 'bind:') === 0) targetAttr = name.slice((P + 'bind:').length);
      else if (name.indexOf('data-' + P + 'bind:') === 0) targetAttr = name.slice(('data-' + P + 'bind:').length);
      else if (name.charAt(0) === ':' && name.length > 1) targetAttr = name.slice(1);
      if (!targetAttr) return;
      var expr = attr.value;
      var baseClasses = targetAttr === 'class' ? el.className : '';
      createEffect(function () {
        var val = evalExpr(expr, scope, { $el: el });
        if (targetAttr === 'class') {
          if (typeof val === 'string') {
            el.className = (baseClasses ? baseClasses + ' ' : '') + val;
          } else if (val && typeof val === 'object') {
            Object.keys(val).forEach(function (cls) {
              cls.split(/\s+/).filter(Boolean).forEach(function (c) { el.classList.toggle(c, Boolean(val[cls])); });
            });
          }
        } else if (targetAttr === 'style' && val && typeof val === 'object') {
          Object.keys(val).forEach(function (k) { el.style[k] = val[k]; });
        } else if (val === false || val === null || val === undefined) {
          el.removeAttribute(targetAttr);
        } else {
          el.setAttribute(targetAttr, val === true ? '' : String(val));
        }
      });
    });
  });`,
	},
	{
		name:     "on",
		triggers: []string{"on", "@"},
		body: `  directives.push(function (el, scope) {
    Array.prototype.slice.call(el.attributes).forEach(function (attr) {
      var name = attr.name;
      var raw = null;
      if (name.indexOf(P + 'on:') === 0) raw = name.slice((P + 'on:').length);
      else if (name.indexOf('data-' + P + 'on:') === 0) raw = name.slice(('data-' + P + 'on:').length);
      else if (name.charAt(0) === '@' && name.length > 1) raw = name.slice(1);
      if (!raw) return;
      var parts = raw.split('.');
      var evt = parts[0];
      var mods = parts.slice(1);
      var expr = attr.value;
      var target = mods.indexOf('window') !== -1 ? root : (mods.indexOf('document') !== -1 ? root.document : el);
      var handler = function (e) {
        if (mods.indexOf('outside') !== -1 && el.contains(e.target)) return;
        if (mods.indexOf('self') !== -1 && e.target !== el) return;
        if (mods.indexOf('prevent') !== -1) e.preventDefault();
        if (mods.indexOf('stop') !== -1) e.stopPropagation();
        evalExpr(expr, scope, { $event: e, $el: el });
      };
      if (mods.indexOf('outside') !== -1) target = root.document;
      target.addEventListener(evt, handler, { once: mods.indexOf('once') !== -1 });
    });
  });`,
	},
	{
		name:     "model",
		triggers: []string{"model", "kui-model"},
		body: `  directives.push(function (el, scope) {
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
      var evtName = (el.tagName === 'SELECT' || isCheckbox || isRadio) ? 'change' : 'input';
      el.addEventListener(evtName, function () {
        var v = isCheckbox ? el.checked : el.value;
        if (mods.indexOf('trim') !== -1 && typeof v === 'string') v = v.trim();
        if (mods.indexOf('number') !== -1 && v !== '') v = Number(v);
        evalExpr(prop + ' = __kuiV', scope, { __kuiV: v });
      });
    });
  });`,
	},
	{
		name:     "if",
		triggers: []string{"if", "kui-if"},
		body: `  directives.push(function (el, scope) {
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
  });`,
	},
	{
		name:     "for",
		triggers: []string{"for", "kui-for"},
		body: `  directives.push(function (el, scope) {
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
  });`,
	},
}
