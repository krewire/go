  function setTheme(mode) {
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
  api.setTheme = setTheme;