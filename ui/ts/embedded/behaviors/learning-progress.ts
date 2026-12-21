  behaviors['learning-progress'] = function (scope) {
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
  };