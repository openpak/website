// Small enhancements on every page. Each one is optional: with scripting off
// the page already works, and these only save a click.
(function () {
  // Copy buttons: data-copy holds the text. Hidden in the markup, so a reader
  // without script never sees a button that does nothing.
  document.querySelectorAll("[data-copy]").forEach(function (b) {
    if (!navigator.clipboard) return;
    b.hidden = false;
    b.addEventListener("click", function () {
      navigator.clipboard.writeText(b.getAttribute("data-copy")).then(function () {
        var label = b.getAttribute("aria-label");
        b.setAttribute("aria-label", b.getAttribute("data-copied") || label);
        b.classList.add("copied");
        setTimeout(function () { b.setAttribute("aria-label", label); b.classList.remove("copied"); }, 1600);
      });
    });
  });
  // The add-friend dialog: the field follows the chosen kind of code, and
  // types the dashes and prefix itself, so what is sent is always well formed.
  document.querySelectorAll("[data-friend-form]").forEach(function (form) {
    var kind = form.querySelector("select[name=kind]");
    var input = form.querySelector("input[name=friend_code]");
    var shapes = {
      handle: { free:true, pattern:"[A-Za-z][A-Za-z0-9]{5,14}", mode:"text" },
      switch: { prefix: "SW-", groups: [4, 4, 4, 4], keep: /[^0-9A-F]/g, pattern: "SW-[0-9A-F]{4}-[0-9A-F]{4}-[0-9A-F]{4}(-[0-9A-F]{4})?", mode: "text" },
      "3ds": { prefix: "", groups: [4, 4, 4], keep: /[^0-9]/g, pattern: "[0-9]{4}-[0-9]{4}-[0-9]{4}", mode: "numeric" },
      // A Nintendo Network ID is a name, not a code: 6 to 16 letters, digits, dots, dashes, underscores, as typed.
      wiiu: { free: true, pattern: "[A-Za-z0-9._\\-]{6,16}", mode: "text" },
      email: { free: true, pattern: "[^@\\s]+@[^@\\s]+", mode: "email" }
    };
    function shape() { return shapes[kind.value] || shapes.handle; }
    function fit() {
      var sh = shape();
      if (sh.free) return;
      var raw = input.value.toUpperCase();
      if (sh.prefix && raw.indexOf(sh.prefix.slice(0, 2)) === 0) raw = raw.slice(2);
      raw = raw.replace(sh.keep, "");
      var parts = [], at = 0;
      sh.groups.forEach(function (n) { if (at < raw.length) parts.push(raw.slice(at, at + n)); at += n; });
      input.value = parts.length ? sh.prefix + parts.join("-") : "";
    }
    function onKind() {
      var sh = shape();
      input.pattern = sh.pattern;
      input.inputMode = sh.mode;
      // Codes are upper case; a name or an address is kept as typed.
      input.autocapitalize = sh.free ? "none" : "characters";
      input.placeholder = kind.options[kind.selectedIndex].getAttribute("data-placeholder") || "";
      fit();
    }
    kind.addEventListener("change", onKind);
    input.addEventListener("input", fit);
    onKind();
  });
  // Opening a :target modal moves focus into it, so a keyboard lands on the form.
  function focusTarget() {
    var m = location.hash && document.querySelector(".modal" + location.hash);
    var f = m && m.querySelector("select, input:not([type=hidden])");
    if (f) f.focus();
  }
  window.addEventListener("hashchange", focusTarget);
  focusTarget();
  // On a phone the account (and admin) section list is a row that scrolls sideways: bring the current
  // page's entry to the middle of it. Set directly, not animated, so reduced motion is respected.
  document.querySelectorAll(".side nav, .settings-nav").forEach(function (nav) {
    var cur = nav.querySelector("[aria-current]");
    if (!cur || nav.scrollWidth <= nav.clientWidth) return;
    var n = nav.getBoundingClientRect(), c = cur.getBoundingClientRect();
    nav.scrollLeft += c.left - n.left - (n.width - c.width) / 2;
  });
  // The language picker submits as soon as a language is chosen.
  document.querySelectorAll("[data-autosubmit]").forEach(function (b) {
    var sel = b.form && b.form.querySelector("select");
    if (!sel) return;
    b.hidden = true;
    sel.addEventListener("change", function () { b.form.submit(); });
  });
  // Destructive forms carrying data-confirm ask before submitting (CSP-safe: no inline onsubmit).
  document.addEventListener("submit", function (e) {
    var form = e.target;
    if (!form || !form.getAttribute) return;
    var msg = form.getAttribute("data-confirm");
    if (msg && !window.confirm(msg)) e.preventDefault();
  });
  // Keep avatar picker tiles (presets, Rewards icons, file upload) mutually exclusive.
  document.querySelectorAll(".picker").forEach(function (picker) {
    var radios = picker.querySelectorAll("input[type=radio]");
    var file = picker.querySelector("input[type=file]");
    radios.forEach(function (r) {
      r.addEventListener("change", function () {
        if (!r.checked) return;
        radios.forEach(function (other) { if (other !== r) other.checked = false; });
        if (file) file.value = "";
      });
    });
    if (file) {
      file.addEventListener("change", function () {
        if (file.value) radios.forEach(function (r) { r.checked = false; });
      });
    }
  });
})();

// Native disclosure keeps the full navigation usable without JavaScript.
(function () {
  const menu = document.querySelector('.compact-nav');
  if (!menu) return;
  document.addEventListener('keydown', function (event) {
    if (event.key === 'Escape' && menu.open) {
      menu.open = false;
      menu.querySelector('summary').focus();
    }
  });
  document.addEventListener('click', function (event) {
    if (!menu.contains(event.target) || event.target.closest('a')) menu.open = false;
  });
  document.addEventListener('focusin', function (event) {
    if (!menu.contains(event.target)) menu.open = false;
  });
})();
