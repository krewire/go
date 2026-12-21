  behaviors.fx = function (scope) {
    var doc = root.document;
    if (!doc || root.__kuiFxBound) return;
    root.__kuiFxBound = true;
    ` + tsEffectsInline() + `
    if (typeof initVisualEffects === 'function') {
      api.disposeFx = initVisualEffects(doc, { prefix: P });
    }
  };