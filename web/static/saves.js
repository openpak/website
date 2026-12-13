// Cloud saves page: filter the game rows, make a picked version the current one, refresh move progress, and poll Nextcloud login. No inline script: the CSP is default-src 'self'.
(function () {
  if (document.querySelector('[data-moving="1"]')) {
    setTimeout(function () { window.location.replace("/account/saves"); }, 3000);
  }
  var ncToggle = document.querySelector('[data-nc-toggle]');
  var ncForm = document.getElementById("nc-form");
  if (ncToggle && ncForm) {
    var openNextcloud = function (scroll) {
      ncForm.hidden = false;
      ncToggle.setAttribute("aria-expanded", "true");
      if (scroll) {
        var sec = document.getElementById("storage");
        if (sec) sec.scrollIntoView({ behavior: "smooth", block: "start" });
      }
      var inp = document.getElementById("nc-server");
      if (inp) inp.focus();
    };
    ncToggle.addEventListener("click", function () {
      if (ncForm.hidden) {
        openNextcloud(false);
      } else {
        ncForm.hidden = true;
        ncToggle.setAttribute("aria-expanded", "false");
      }
    });
    document.querySelectorAll('[data-nc-open]').forEach(function (el) {
      el.addEventListener("click", function (e) {
        e.preventDefault();
        openNextcloud(true);
      });
    });
    if (window.location.hash === "#nextcloud") {
      openNextcloud(true);
    }
  }
  var nc = document.querySelector('[data-nc-poll="1"]');
  if (nc) {
    var poll = function () {
      var body = new URLSearchParams();
      body.set("csrf", nc.getAttribute("data-nc-csrf") || "");
      body.set("flow_token", nc.getAttribute("data-nc-token") || "");
      fetch("/account/saves/storage/nextcloud/poll", {
        method: "POST",
        headers: { "Content-Type": "application/x-www-form-urlencoded" },
        body: body.toString()
      }).then(function (r) { return r.json(); }).then(function (data) {
        if (data && data.redirect && (data.status === "done" || data.status === "error")) {
          window.location.replace(data.redirect);
          return;
        }
        setTimeout(poll, 2500);
      }).catch(function () {
        setTimeout(poll, 4000);
      });
    };
    setTimeout(poll, 2500);
  }
  var q = document.getElementById("saves-q");
  var consoleSel = document.getElementById("saves-console");
  var list = document.getElementById("saves-list");
  var empty = document.getElementById("saves-empty");
  var count = document.getElementById("saves-count");
  if (!list) return;
  var rows = Array.prototype.slice.call(list.querySelectorAll(".saves-row"));
  var showing = count.getAttribute("data-showing") || "Showing";

  function apply() {
    var term = (q.value || "").trim().toLowerCase();
    var c = consoleSel.value;
    var shown = 0;
    rows.forEach(function (row) {
      var ok = (!term || (row.getAttribute("data-name") || "").toLowerCase().indexOf(term) !== -1) &&
               (!c || row.getAttribute("data-console") === c);
      row.hidden = !ok;
      if (ok) shown++;
    });
    empty.hidden = shown !== 0;
    count.textContent = showing + " " + shown + " / " + rows.length;
  }
  [q, consoleSel].forEach(function (el) {
    el.addEventListener("input", apply);
    el.addEventListener("change", apply);
  });
  apply();

  // Picking a version makes it the current one: the form's own action is restore. The
  // buttons then act on the current version; without script a noscript button submits.
  rows.forEach(function (row) {
    var form = row.querySelector("form");
    form.querySelector("select[name=version]").addEventListener("change", function () { form.submit(); });
    form.addEventListener("submit", function (e) {
      var msg = e.submitter && e.submitter.getAttribute("data-confirm");
      if (msg && !confirm(msg)) e.preventDefault();
    });
  });
})();
