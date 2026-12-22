(function () {
  "use strict";

  var slot = document.querySelector("[data-widget-slot]");
  if (!slot || location.hostname !== "mira.alterfo.ru") {
    return;
  }
  var list = slot.querySelector("[data-widget-list]");
  if (!list) {
    return;
  }

  var api = "https://mail.alterfo.ru/api/widget";
  var parts = location.pathname.split("/").filter(Boolean);
  var locale = parts[0] || "en";
  if (["en", "zh", "tr"].indexOf(locale) === -1) {
    locale = "en";
  }
  var page = parts.length > 1 ? parts[1] : "catalog";

  var visitor = "";
  try {
    visitor = localStorage.getItem("mira_lab_visitor") || "";
  } catch (error) {
    visitor = "";
  }
  if (!/^[A-Za-z0-9_-]{8,128}$/.test(visitor)) {
    if (window.crypto && typeof window.crypto.randomUUID === "function") {
      visitor = "v-" + window.crypto.randomUUID();
    } else {
      visitor = "v-" + Date.now().toString(36) + "-" + Math.random().toString(36).slice(2) + Math.random().toString(36).slice(2);
    }
    try {
      localStorage.setItem("mira_lab_visitor", visitor);
    } catch (error) {
    }
  }

  function click(widget, variant) {
    var body = JSON.stringify({ visitor: visitor, widget: widget, variant: variant });
    if (navigator.sendBeacon && navigator.sendBeacon(api + "/click", body)) {
      return;
    }
    fetch(api + "/click", {
      method: "POST",
      headers: { "Content-Type": "text/plain;charset=UTF-8" },
      body: body,
      keepalive: true
    }).catch(function () {});
  }

  var query = "?visitor=" + encodeURIComponent(visitor) +
    "&page=" + encodeURIComponent(page) +
    "&locale=" + encodeURIComponent(locale);

  fetch(api + "/assign" + query, { headers: { "Accept": "application/json" } })
    .then(function (response) {
      if (!response.ok) {
        return null;
      }
      return response.json();
    })
    .then(function (data) {
      if (!data || !Array.isArray(data.widgets) || data.widgets.length === 0) {
        return;
      }
      var fragment = document.createDocumentFragment();
      data.widgets.forEach(function (widget) {
        if (!widget || typeof widget.id !== "string" || typeof widget.text !== "string") {
          return;
        }
        var card = document.createElement("article");
        card.className = "ds-card widget-card";
        var copy = document.createElement("p");
        copy.className = "widget-copy";
        copy.textContent = widget.text;
        card.appendChild(copy);
        var href = typeof widget.href === "string" ? widget.href : "";
        var cta = typeof widget.cta === "string" ? widget.cta : "";
        if (cta && (href.charAt(0) === "#" || href.charAt(0) === "/" || href.indexOf("https://mira.alterfo.ru/") === 0)) {
          var link = document.createElement("a");
          link.className = "ds-btn ds-btn--ghost widget-cta";
          link.textContent = cta;
          link.href = href;
          link.addEventListener("click", function () {
            click(widget.id, widget.variant);
          });
          card.appendChild(link);
        }
        fragment.appendChild(card);
      });
      if (fragment.childNodes.length === 0) {
        return;
      }
      list.appendChild(fragment);
      slot.hidden = false;
    })
    .catch(function () {});
})();
