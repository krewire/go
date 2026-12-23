  behaviors.fx = function (scope) {
    var doc = root.document;
    if (!doc || root.__krwFxBound) return;
    root.__krwFxBound = true;
    ` + tsEffectsInline() + `
    if (typeof initVisualEffects === 'function') {
      api.disposeFx = initVisualEffects(doc, { prefix: P });
    }
  };