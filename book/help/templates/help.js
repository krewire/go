// Help center dynamic widgets. Progressive enhancement only: the widgets stay
// hidden until the API answers /status, and every failure leaves the static
// article readable. Server text is inserted with textContent, never as HTML.
(function () {
  "use strict";
  var root = document.querySelector("[data-help-api]");
  if (!root || !window.fetch) return;
  var api = root.getAttribute("data-help-api").replace(/\/$/, "");
  var article = root.getAttribute("data-article");
  var version = root.getAttribute("data-version");
  var t = {};
  try { t = JSON.parse(document.getElementById("help-i18n").textContent); } catch (e) { t = {}; }

  function call(method, path, body) {
    var ctl = window.AbortController ? new AbortController() : null;
    var timer = ctl ? setTimeout(function () { ctl.abort(); }, 5000) : 0;
    return fetch(api + path, {
      method: method, credentials: "same-origin", signal: ctl ? ctl.signal : undefined,
      headers: body ? { "Content-Type": "application/json" } : {},
      body: body ? JSON.stringify(body) : undefined
    }).then(function (r) {
      clearTimeout(timer);
      if (!r.ok) { var err = new Error("HTTP " + r.status); err.status = r.status; throw err; }
      return r.json();
    });
  }
  function status(section, text) {
    var p = section.querySelector("[data-status]");
    if (p) p.textContent = text;
  }
  function failed(section) {
    return function (err) { status(section, err && err.status === 429 ? t.limited : t.unavailable); };
  }
  function unavailable() {
    var n = root.querySelector("[data-help-unavailable]");
    if (n) n.hidden = false;
  }

  call("GET", "/status").then(function (s) {
    var sections = root.querySelectorAll("[data-help-dynamic]");
    for (var i = 0; i < sections.length; i++) sections[i].hidden = false;
    if (!s.feedback) root.querySelector(".help-feedback").hidden = true;
    if (!s.comments) root.querySelector(".help-comments").hidden = true;
    if (!s.subscriptions) root.querySelector(".help-subscribe").hidden = true;
    wireFeedback(); wireComments(); wireSubscribe();
  }, unavailable);

  function wireFeedback() {
    var sec = root.querySelector(".help-feedback");
    var note = sec.querySelector("[data-feedback-comment]");
    var buttons = sec.querySelectorAll("[data-helpful]");
    for (var i = 0; i < buttons.length; i++) {
      buttons[i].addEventListener("click", function (ev) {
        var helpful = ev.currentTarget.getAttribute("data-helpful") === "yes";
        if (!helpful && note.hidden) { note.hidden = false; note.focus(); return; }
        call("POST", "/feedback", { article: article, version: version, helpful: helpful, comment: note.value })
          .then(function () { status(sec, t.thanks); for (var j = 0; j < buttons.length; j++) buttons[j].disabled = true; },
            failed(sec));
      });
    }
  }

  function wireComments() {
    var sec = root.querySelector(".help-comments");
    var list = sec.querySelector("[data-comment-list]");
    call("GET", "/comments?article=" + encodeURIComponent(article)).then(function (res) {
      (res.comments || []).forEach(function (c) {
        var li = document.createElement("li");
        var who = document.createElement("strong");
        who.textContent = c.author;
        var body = document.createElement("p");
        body.textContent = c.body;
        li.appendChild(who); li.appendChild(body); list.appendChild(li);
      });
    }, failed(sec));
    sec.querySelector("[data-comment-form]").addEventListener("submit", function (ev) {
      ev.preventDefault();
      var f = ev.currentTarget;
      call("POST", "/comments", { article: article, author: f.name.value, body: f.body.value })
        .then(function () { f.reset(); status(sec, t.pending); }, failed(sec));
    });
  }

  function wireSubscribe() {
    var sec = root.querySelector(".help-subscribe");
    sec.querySelector("[data-subscribe-form]").addEventListener("submit", function (ev) {
      ev.preventDefault();
      var f = ev.currentTarget;
      call("POST", "/subscribe", { email: f.email.value, article: article })
        .then(function () { f.reset(); status(sec, t.subscribed); }, failed(sec));
    });
  }
})();
