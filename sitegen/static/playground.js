/* Belay playground glue — the site's only JavaScript page. Vanilla, local
   WASM only: no third-party code, no tracking, no storage, no network calls.
   The checker is embedded as base64 in assets/checkwasm.js, so there is one
   decode path and the page works identically from file:// and over http(s). */
(function () {
  "use strict";
  var $ = function (id) { return document.getElementById(id); };
  var source = $("pg-source"), pane = $("pg-diagnostics"), count = $("pg-count");
  var preset = $("pg-preset"), checkBtn = $("pg-check"), resetBtn = $("pg-reset");
  if (!source || !pane || !count || !preset || !checkBtn || !resetBtn) return;
  var initialPreset = Math.max(preset.selectedIndex, 0);
  function node(tag, cls, text) { var n = document.createElement(tag); if (cls) n.className = cls; if (text !== undefined) n.textContent = text; return n; }
  function setPane(cls, nodes) { pane.textContent = ""; pane.className = "pg-diagnostics" + (cls ? " " + cls : ""); nodes.forEach(function (n) { pane.appendChild(n); }); }
  function placeholder(text) { count.textContent = ""; setPane("", [node("p", "pg-placeholder", text)]); }
  function showError(msg) { count.textContent = "error"; setPane("pg-error", [node("p", "pg-error-message", "Checker error: " + msg)]); }
  function renderResult(data) {
    if (!data || typeof data !== "object") return showError("unexpected response from the checker");
    if (typeof data.error === "string") return showError(data.error);
    if (!Array.isArray(data.diagnostics)) return showError("response has no diagnostics array");
    var diags = data.diagnostics;
    count.textContent = (diags.length === 1 ? "1 diagnostic" : diags.length + " diagnostics");
    if (diags.length === 0) return setPane("pg-clean", [node("p", "pg-clean-message", "Check-green — no diagnostics.")]);
    setPane("", diags.map(function (d) {
      var box = node("div", "diagnostic"), head = node("p", "diagnostic-head");
      head.appendChild(node("code", "diagnostic-code", String(d.code || "")));
      head.appendChild(node("span", "diagnostic-loc", (d.line || 0) + ":" + (d.col || 0)));
      box.appendChild(head);
      box.appendChild(node("p", "diagnostic-message", String(d.msg || "")));
      if (Array.isArray(d.hints) && d.hints.length) {
        var ul = node("ul", "diagnostic-hints");
        d.hints.forEach(function (hint) {
          var li = node("li");
          li.appendChild(node("span", "hint-tag", "hint:"));
          li.appendChild(document.createTextNode(" " + hint));
          ul.appendChild(li);
        });
        box.appendChild(ul);
      }
      return box;
    }));
  }
  function runCheck() {
    if (typeof window.belayCheck !== "function") return showError("the checker is not loaded yet");
    try { renderResult(JSON.parse(window.belayCheck("playground.belay", source.value))); }
    catch (err) { showError(err && err.message ? err.message : String(err)); }
  }
  function decodeChecker() {
    if (typeof window.CHECK_WASM_BASE64 !== "string") throw new Error("embedded checker asset is missing");
    var bin = atob(window.CHECK_WASM_BASE64), bytes = new Uint8Array(bin.length);
    for (var i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
    return bytes;
  }
  function loadChecker() {
    var go = new Go();
    return WebAssembly.instantiate(decodeChecker(), go.importObject).then(function (result) {
      go.run(result.instance);
      if (typeof window.belayCheck !== "function") throw new Error("belayCheck was not registered");
    }).catch(function (err) {
      showError("the checker failed to initialize (" + (err && err.message ? err.message : String(err)) + "); nothing left this page");
      throw err;
    });
  }
  var ready = loadChecker();
  ready.catch(function () {});
  checkBtn.addEventListener("click", function () { ready.then(runCheck, function () {}); });
  preset.addEventListener("change", function () {
    var opt = preset.options[preset.selectedIndex];
    if (opt) { source.value = opt.getAttribute("data-source") || ""; source.focus(); }
  });
  resetBtn.addEventListener("click", function () {
    preset.selectedIndex = initialPreset;
    var opt = preset.options[initialPreset];
    source.value = (opt && opt.getAttribute("data-source")) || "";
    placeholder("Press Check.");
  });
})();
