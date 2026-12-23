// The draft editor. The form works without this file; the script adds the live preview, the
// unsaved-changes guard, adding items, undoing a removal and filling a new item from the
// services already published. toot(), plainToot() and levelOf() mirror toot.go and model.go
// (TestPreviewScriptMatchesServer): the server
// still builds the post that goes out, this only shows it while the person types.
(function () {
  "use strict";

  // ------------------------------------------------------------- mirrors of the Go code

  // numbers: "1.12.0-753" -> [[1,12,0], "-753", false]; "stable-11509-1" -> [[11509], "-1", true].
  function numbers(v) {
    v = v.toLowerCase().replace(/^v/, "");
    var prefixed = false, w = /^([^0-9]*-)(?=[0-9])/.exec(v);
    if (w) { v = v.slice(w[1].length); prefixed = true; }
    var m = /^[0-9]+(?:\.[0-9]+)*/.exec(v);
    if (!m) return null;
    return [m[0].split(".").map(Number), v.slice(m[0].length), prefixed];
  }
  function levelOf(from, to) {
    var a = numbers(from), b = numbers(to);
    if (!a || !b) return "";
    for (var i = 0; i < Math.max(a[0].length, b[0].length); i++) {
      if ((a[0][i] || 0) !== (b[0][i] || 0)) {
        return a[2] || b[2] ? "" : ["major", "minor", "patch"][Math.min(i, 2)];
      }
    }
    var same = a[0].length === b[0].length && a[1] === b[1] && from.replace(/^v/, "") === to.replace(/^v/, "");
    return same ? "" : "rebuild";
  }
  // sections: [[family, title]...] in the post's order.
  function toot(items, sections, link, tags) {
    var out = "";
    sections.forEach(function (s) {
      var list = items.filter(function (it) { return it.family === s[0]; });
      if (!list.length) return;
      out += (out ? "\n" : "") + "## " + s[1] + "\n\n";
      list.forEach(function (it) {
        var label = it.name + (it.component ? " (" + it.component + ")" : "");
        var ver = it.from || it.to ? it.from + "→" + it.to : "";
        if (it.url) out += "- " + label + (ver ? " " + ver : "") + "\n  - " + it.url + "\n";
        else out += "- " + label + "\n" + (ver ? "  - " + ver + "\n" : "");
      });
    });
    return ending(out.replace(/\n+$/, ""), link, tags);
  }
  // The same post without Markdown (posting.markdown: false).
  function plainToot(items, sections, link, tags) {
    var parts = [];
    sections.forEach(function (s) {
      var lines = items.filter(function (it) { return it.family === s[0]; }).map(function (it) {
        return "• " + it.name + (it.component ? " (" + it.component + ")" : "") +
          (it.from || it.to ? " " + it.from + "→" + it.to : "") + (it.url ? " · " + it.url : "");
      });
      if (lines.length) parts.push(s[1] + "\n\n" + lines.join("\n"));
    });
    return ending(parts.join("\n\n"), link, tags);
  }
  // Nothing typed yet has no ending: the page says so instead.
  function ending(out, link, tags) {
    if (!out) return out;
    return out + (link ? "\n\n" + link : "") + (tags ? "\n\n" + tags : "");
  }
  if (typeof module !== "undefined") { module.exports = { levelOf: levelOf, toot: toot, plainToot: plainToot }; return; }

  // ------------------------------------------------------------------------- the page

  var form = document.getElementById("edit");
  if (!form) return;
  var $ = function (id) { return document.getElementById(id); };
  var list = $("items"), rows = form.elements.rows, text = form.dataset;
  var isNew = form.getAttribute("action") === "/drafts";
  var dirty = false;
  var sections = Array.prototype.map.call($("item-tpl").content.querySelectorAll('[data-f="family"]'), function (r) { return [r.value, r.dataset.title]; });

  function all(sel, root) { return Array.prototype.slice.call((root || document).querySelectorAll(sel)); }
  function boxes() { return all(".ed-item", list); }
  function field(box, f) { return box.querySelector('[data-f="' + f + '"]'); }
  function val(box, f) {
    if (f === "family") { var r = box.querySelector('[data-f="family"]:checked'); return r ? r.value : ""; }
    var v = field(box, f).value.trim();
    return f === "url" ? v.toLowerCase().replace(/^https:\/\//, "").replace(/\/$/, "") : v;
  }
  function removed(box) { return field(box, "remove").checked; }
  // Like readForm: a row with nothing typed is not an item.
  function empty(box) {
    return ["app", "name", "component", "from", "to", "url", "upstream", "note", "note_en"].every(function (f) { return !val(box, f); });
  }
  function level(box) { return val(box, "level") || levelOf(val(box, "from"), val(box, "to")); }

  function summary(box) {
    var d = box.querySelector("details"), fam = box.querySelector('[data-f="family"]:checked');
    var set = function (k, v) { all('[data-s="' + k + '"]', box).forEach(function (e) { e.textContent = v; }); };
    var name = val(box, "name"), comp = val(box, "component"), lv = level(box);
    set("name", name || text.newItem);
    set("component", comp ? "(" + comp + ")" : "");
    set("url", val(box, "url"));
    if (fam) {
      ["bolha", "gcn", "both"].forEach(function (f) { d.classList.toggle("fam-" + f, f === fam.value); });
      var p = box.querySelector('[data-s="family"]');
      p.className = "pill fam fam-" + fam.value;
      p.textContent = fam.dataset.label;
    }
    var lp = box.querySelector('[data-s="level"]');
    lp.hidden = !lv;
    lp.textContent = lv;
    lp.className = "pill" + (lv === "major" ? " warn" : lv === "minor" ? " info" : "");
    box.querySelector('[data-s="security"]').hidden = !field(box, "security").checked;
    var ver = box.querySelector('[data-s="ver"]'), from = val(box, "from"), to = val(box, "to");
    ver.hidden = !(from || to);
    ver.querySelector("s").textContent = from;
    ver.querySelector("b").textContent = to;
    var auto = levelOf(from, to);
    field(box, "level").options[0].textContent = text.auto + (auto ? " (" + auto + ")" : "");
    box.querySelector(".cofre-hint").hidden = !/^cofre/i.test(name);
    d.hidden = removed(box);
    box.querySelector(".gone").hidden = !removed(box);
  }

  function counts(root) {
    all("textarea", root).forEach(function (t) {
      var c = t.parentNode.querySelector("[data-count]");
      if (c) c.textContent = t.value.length + " / " + c.dataset.count;
    });
  }

  function live() { return boxes().filter(function (b) { return !removed(b) && !empty(b); }); }

  function refresh() {
    var pv = $("preview"), post = (pv.hasAttribute("data-plain") ? plainToot : toot)(live().map(function (b) {
      return { name: val(b, "name"), component: val(b, "component"), family: val(b, "family"), from: val(b, "from"), to: val(b, "to"), url: val(b, "url") };
    }), sections, pv.dataset.link, pv.dataset.tags);
    pv.textContent = post || pv.dataset.empty;
    var ch = $("chars"), n = Array.from(post).length;
    ch.textContent = n + " / " + ch.dataset.max;
    ch.classList.toggle("warn-text", n > Number(ch.dataset.max));

    var st = $("state");
    st.classList.toggle("dirty", dirty && !isNew);
    st.querySelector("span").textContent = dirty && !isNew ? text.dirty : st.dataset.saved;
    all(".publish").forEach(function (b) { b.disabled = dirty || b.hasAttribute("data-off"); });
    if (!isNew) {
      $("save").hidden = !dirty;
      $("save").classList.toggle("secondary", !dirty);
    }
    $("savebar").hidden = !dirty || isNew;

    var open = boxes().some(function (b) { return !removed(b) && b.querySelector("details").open; });
    $("toggle-all").textContent = open ? text.closeAll : text.openAll;
    var full = boxes().filter(function (b) { return !removed(b); }).length >= Number($("add").dataset.max) || Number(rows.value) >= Number($("add").dataset.max) + 5;
    $("add").disabled = full;
    $("add-max").hidden = !full;
  }

  function changed() { dirty = true; refresh(); }

  // ------------------------------------------------- filling a new item from its name

  var known = all("#known option").map(function (o) { return { name: o.value, d: o.dataset }; });

  function slug(s) {
    return s.normalize("NFD").replace(/[̀-ͯ]/g, "").toLowerCase().replace(/[^a-z0-9.]+/g, "-").replace(/^[-.]+|[-.]+$/g, "").slice(0, 48);
  }
  // A field the script filled may change again; one the person typed never does.
  function suggest(box, f, v) {
    var el = field(box, f);
    if (el.value && el.value !== el.dataset.filled) return;
    el.value = v;
    el.dataset.filled = v;
  }
  function fill(box) {
    if (!box.hasAttribute("data-fresh")) return;
    var name = val(box, "name"), comp = val(box, "component");
    var hits = known.filter(function (k) { return k.name.toLowerCase() === name.toLowerCase(); });
    var part = hits.filter(function (k) { return k.d.component.toLowerCase() === comp.toLowerCase(); });
    if (part.length) hits = part;
    // Only what every match agrees on: a service with several parts waits for the part.
    var agreed = function (f) { return hits.length && hits.every(function (k) { return k.d[f] === hits[0].d[f]; }) ? hits[0].d[f] : ""; };
    suggest(box, "app", agreed("app") || slug(name));
    suggest(box, "from", agreed("to"));
    suggest(box, "url", /^cofre/i.test(name) ? "" : agreed("url"));
    var fam = agreed("family");
    if (fam && !box.hasAttribute("data-family-set")) {
      box.querySelector('[data-f="family"][value="' + fam + '"]').checked = true;
    }
  }

  // ------------------------------------------------------------------------- events

  function wire(box) {
    box.querySelector(".rm").hidden = true;
    box.querySelector(".rm-btn").hidden = false;
    box.querySelector(".close-btn").hidden = false;
    box.lastLevel = levelOf(val(box, "from"), val(box, "to"));
    counts(box);
    summary(box);
  }

  form.addEventListener("input", function (e) {
    var t = e.target, box = t.closest(".ed-item"), f = t.dataset.f;
    if (box) {
      if (f === "family") box.setAttribute("data-family-set", "");
      if (f === "name" || f === "component") fill(box);
      if (f === "name" || f === "component" || f === "from" || f === "to") {
        // A level that was the automatic one follows the versions.
        var now = levelOf(val(box, "from"), val(box, "to")), sel = field(box, "level");
        if (now !== box.lastLevel && sel.value && sel.value === box.lastLevel) sel.value = now;
        box.lastLevel = now;
      }
      summary(box);
    }
    if (t.tagName === "TEXTAREA") counts(t.parentNode.parentNode);
    changed();
  });

  form.addEventListener("click", function (e) {
    var b = e.target.closest("button"), box = b && b.closest(".ed-item");
    if (!b) return;
    if (b.id === "add") {
      var i = Number(rows.value), tmp = document.createElement("div");
      tmp.innerHTML = $("item-tpl").innerHTML.replace(/NNN/g, String(i)); // the server's own markup, nothing typed
      box = tmp.firstElementChild;
      list.appendChild(box);
      rows.value = i + 1;
      box.setAttribute("data-fresh", "");
      wire(box);
      changed();
      field(box, "name").focus();
    } else if (b.id === "toggle-all") {
      var any = boxes().some(function (x) { return !removed(x) && x.querySelector("details").open; });
      boxes().forEach(function (x) { x.querySelector("details").open = !any; });
    } else if (b.classList.contains("rm-btn")) {
      if (box.hasAttribute("data-fresh") && empty(box)) {
        box.remove();
        $("add").focus();
      } else {
        field(box, "remove").checked = true;
        summary(box);
        box.querySelector(".undo-btn").focus();
      }
      changed();
    } else if (b.classList.contains("undo-btn")) {
      field(box, "remove").checked = false;
      summary(box);
      box.querySelector("summary").focus();
      changed();
    } else if (b.classList.contains("close-btn")) {
      box.querySelector("details").open = false;
      box.querySelector("summary").focus();
    }
  });
  list.addEventListener("toggle", refresh, true);

  // A link in the error list opens the item it points to.
  document.addEventListener("click", function (e) {
    var a = e.target.closest('.notice a[href^="#"]'), el = a && $(a.getAttribute("href").slice(1));
    if (!el) return;
    var d = el.closest("details");
    if (d) d.open = true;
    e.preventDefault();
    (el.tagName === "DETAILS" ? el.querySelector("summary") : el).focus();
  });

  // Leaving with unsaved changes asks first; sending any form of the page does not.
  var sending = false;
  document.addEventListener("submit", function () { sending = true; });
  window.addEventListener("pageshow", function () { sending = false; });
  window.addEventListener("beforeunload", function (e) {
    if (dirty && !sending) { e.preventDefault(); e.returnValue = ""; }
  });

  // ------------------------------------------------------------------------- start

  // The blank rows are for pages without the script; a new round keeps one to start with.
  boxes().forEach(function (box) {
    if (!box.hasAttribute("data-blank")) return;
    if (isNew && !list.querySelector(".ed-item:not([data-blank])") && box === list.firstElementChild) {
      box.setAttribute("data-fresh", "");
    } else {
      box.remove();
    }
  });
  boxes().forEach(wire);
  counts(form);
  $("add").hidden = false;
  $("toggle-all").hidden = false;
  dirty = form.hasAttribute("data-unsaved");
  refresh();
})();
