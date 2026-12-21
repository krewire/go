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
        if (root.console && root.console.warn) root.console.warn('[KrewireTS] eval error:', expr, err);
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
