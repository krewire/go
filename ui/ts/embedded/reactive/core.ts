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
    if (obj.__krwProxy) return obj;
    var deps = new Map();
    var proxy = new Proxy(obj, {
      get: function (target, key, receiver) {
        if (key === '__krwProxy') return true;
        if (key === '__krwRaw') return target;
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
    var src = String(expr || '').trim();
    if (!src) return undefined;
    var ctx = scope || {};
    var i = 0;
    var n = src.length;
    var safeGlobals = {
      Math: root.Math || Math,
      String: String,
      Number: Number,
      Boolean: Boolean,
      Array: Array,
      Object: Object,
      JSON: root.JSON || JSON,
      parseInt: parseInt,
      parseFloat: parseFloat,
      isNaN: isNaN
    };
    function skipWS() { while (i < n && /\s/.test(src[i])) i++; }
    function readIdent() {
      var s = i;
      while (i < n && /[a-zA-Z0-9_$]/.test(src[i])) i++;
      return src.slice(s, i);
    }
    function readStr(q) {
      i++;
      var out = '';
      while (i < n && src[i] !== q) {
        if (src[i] === '\\' && i + 1 < n) {
          i++;
          var ch = src[i];
          if (ch === 'n') out += '\n';
          else if (ch === 't') out += '\t';
          else if (ch === 'r') out += '\r';
          else out += ch;
        } else {
          out += src[i];
        }
        i++;
      }
      if (i < n) i++;
      return out;
    }
    function readNum() {
      var s = i;
      while (i < n && /[0-9]/.test(src[i])) i++;
      if (src[i] === '.' && /[0-9]/.test(src[i + 1] || '')) {
        i++;
        while (i < n && /[0-9]/.test(src[i])) i++;
      }
      return Number(src.slice(s, i));
    }
    function lookup(name) {
      if (extra && Object.prototype.hasOwnProperty.call(extra, name)) return extra[name];
      if (ctx && (name in ctx)) return ctx[name];
      if (Object.prototype.hasOwnProperty.call(safeGlobals, name)) return safeGlobals[name];
      return undefined;
    }
    function parseStatements() {
      var last;
      while (i < n) {
        skipWS();
        if (i >= n) break;
        last = parseAssign();
        skipWS();
        if (src[i] === ';') { i++; continue; }
        break;
      }
      return last;
    }
    function parseAssign() {
      skipWS();
      var save = i;
      if (/[a-zA-Z_$]/.test(src[i] || '')) {
        var name = readIdent();
        skipWS();
        if (src[i] === '=' && src[i + 1] !== '=') {
          i++;
          var val = parseAssign();
          if (name !== '__proto__' && name !== 'constructor' && name !== 'prototype') {
            ctx[name] = val;
          }
          return val;
        }
        var target = lookup(name);
        if (src[i] === '.' || src[i] === '[') {
          var key = null;
          var parent = null;
          while (src[i] === '.' || src[i] === '[') {
            if (src[i] === '.') {
              i++;
              skipWS();
              key = readIdent();
            } else {
              i++;
              key = parseTernary();
              skipWS();
              if (src[i] === ']') i++;
            }
            parent = target;
            skipWS();
            if (src[i] === '=' && src[i + 1] !== '=') {
              i++;
              var pval = parseAssign();
              if (parent && typeof parent === 'object' && key !== '__proto__' && key !== 'constructor' && key !== 'prototype') {
                parent[key] = pval;
              }
              return pval;
            }
            target = (parent != null && key !== '__proto__' && key !== 'constructor' && key !== 'prototype') ? parent[key] : undefined;
          }
        }
      }
      i = save;
      return parseTernary();
    }
    function parseTernary() {
      var c = parseNullish();
      skipWS();
      if (src[i] === '?' && src[i + 1] !== '?') {
        i++;
        var t = parseAssign();
        skipWS();
        if (src[i] === ':') i++;
        var f = parseAssign();
        return c ? t : f;
      }
      return c;
    }
    function parseNullish() {
      var l = parseOr();
      while (skipWS(), src.slice(i, i + 2) === '??') {
        i += 2;
        var r = parseOr();
        l = (l !== null && l !== undefined) ? l : r;
      }
      return l;
    }
    function parseOr() {
      var l = parseAnd();
      while (skipWS(), src.slice(i, i + 2) === '||') {
        i += 2;
        var r = parseAnd();
        l = l || r;
      }
      return l;
    }
    function parseAnd() {
      var l = parseEq();
      while (skipWS(), src.slice(i, i + 2) === '&&') {
        i += 2;
        var r = parseEq();
        l = l && r;
      }
      return l;
    }
    function parseEq() {
      var l = parseRel();
      while (true) {
        skipWS();
        if (src.slice(i, i + 3) === '===') { i += 3; l = l === parseRel(); }
        else if (src.slice(i, i + 3) === '!==') { i += 3; l = l !== parseRel(); }
        else if (src.slice(i, i + 2) === '==') { i += 2; l = l == parseRel(); }
        else if (src.slice(i, i + 2) === '!=') { i += 2; l = l != parseRel(); }
        else break;
      }
      return l;
    }
    function parseRel() {
      var l = parseAdd();
      while (true) {
        skipWS();
        if (src.slice(i, i + 2) === '<=') { i += 2; l = l <= parseAdd(); }
        else if (src.slice(i, i + 2) === '>=') { i += 2; l = l >= parseAdd(); }
        else if (src[i] === '<') { i++; l = l < parseAdd(); }
        else if (src[i] === '>') { i++; l = l > parseAdd(); }
        else break;
      }
      return l;
    }
    function parseAdd() {
      var l = parseMul();
      while (true) {
        skipWS();
        if (src[i] === '+') { i++; l = l + parseMul(); }
        else if (src[i] === '-') { i++; l = l - parseMul(); }
        else break;
      }
      return l;
    }
    function parseMul() {
      var l = parseUnary();
      while (true) {
        skipWS();
        if (src[i] === '*') { i++; l = l * parseUnary(); }
        else if (src[i] === '/') { i++; l = l / parseUnary(); }
        else if (src[i] === '%') { i++; l = l % parseUnary(); }
        else break;
      }
      return l;
    }
    function parseUnary() {
      skipWS();
      if (src[i] === '!') { i++; return !parseUnary(); }
      if (src[i] === '-') { i++; return -parseUnary(); }
      if (src[i] === '+') { i++; return +parseUnary(); }
      return parsePostfix();
    }
    function parseArgs() {
      var args = [];
      i++;
      skipWS();
      while (i < n && src[i] !== ')') {
        args.push(parseTernary());
        skipWS();
        if (src[i] === ',') { i++; skipWS(); }
        else break;
      }
      if (src[i] === ')') i++;
      return args;
    }
    function parsePostfix() {
      var val = parsePrimary();
      var owner = null;
      while (true) {
        skipWS();
        if (src[i] === '.') {
          i++;
          skipWS();
          var prop = readIdent();
          if (prop === '__proto__' || prop === 'constructor' || prop === 'prototype') {
            owner = val;
            val = undefined;
          } else {
            owner = val;
            val = val != null ? val[prop] : undefined;
          }
        } else if (src[i] === '[') {
          i++;
          var idx = parseTernary();
          skipWS();
          if (src[i] === ']') i++;
          owner = val;
          val = (val != null && idx !== '__proto__' && idx !== 'constructor' && idx !== 'prototype') ? val[idx] : undefined;
        } else if (src[i] === '(') {
          var args = parseArgs();
          val = typeof val === 'function' ? val.apply(owner, args) : undefined;
          owner = null;
        } else {
          break;
        }
      }
      return val;
    }
    function parsePrimary() {
      skipWS();
      var ch = src[i];
      if (ch === '(') {
        i++;
        var v = parseTernary();
        skipWS();
        if (src[i] === ')') i++;
        return v;
      }
      if (ch === "'" || ch === '"') return readStr(ch);
      if (/[0-9]/.test(ch || '')) return readNum();
      if (ch === '{') {
        i++;
        var obj = {};
        skipWS();
        while (i < n && src[i] !== '}') {
          var k = (src[i] === "'" || src[i] === '"') ? readStr(src[i]) : readIdent();
          skipWS();
          var ov;
          if (src[i] === ':') { i++; ov = parseTernary(); }
          else { ov = lookup(k); }
          if (k && k !== '__proto__' && k !== 'constructor' && k !== 'prototype') obj[k] = ov;
          skipWS();
          if (src[i] === ',') { i++; skipWS(); }
          else break;
        }
        if (src[i] === '}') i++;
        return obj;
      }
      if (ch === '[') {
        i++;
        var arr = [];
        skipWS();
        while (i < n && src[i] !== ']') {
          arr.push(parseTernary());
          skipWS();
          if (src[i] === ',') { i++; skipWS(); }
          else break;
        }
        if (src[i] === ']') i++;
        return arr;
      }
      if (/[a-zA-Z_$]/.test(ch || '')) {
        var id = readIdent();
        if (id === 'true') return true;
        if (id === 'false') return false;
        if (id === 'null') return null;
        if (id === 'undefined') return undefined;
        return lookup(id);
      }
      return undefined;
    }
    try {
      return parseStatements();
    } catch (err) {
      if (root.console && root.console.warn) root.console.warn('[KrewireTS] eval error:', expr, err);
      return undefined;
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
    if (el !== scope.__krwRoot && hasAttr(el, 'data')) return; // nested scope handled separately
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
    scope.__krwRoot = el;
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
    el.__krwScope = scope;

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
