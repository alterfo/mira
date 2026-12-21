(function () {
  var grid = document.getElementById("product-grid");
  if (!grid) return;

  var search = document.getElementById("search");
  var count = document.getElementById("result-count");
  var empty = document.getElementById("no-results");
  var chips = Array.prototype.slice.call(document.querySelectorAll(".chip[data-filter]"));
  var cards = Array.prototype.slice.call(grid.querySelectorAll(".product-card"));
  var template = grid.getAttribute("data-result-template") || "{n}";
  var locale = document.documentElement.lang || undefined;
  var active = "all";

  function normalize(value) {
    return value.toLocaleLowerCase(locale);
  }

  var haystacks = cards.map(function (card) {
    return normalize(card.textContent || "");
  });

  function render() {
    var query = search ? normalize(search.value.trim()) : "";
    var shown = 0;
    cards.forEach(function (card, index) {
      var categoryMatch = active === "all" || card.getAttribute("data-category") === active;
      var queryMatch = query === "" || haystacks[index].indexOf(query) !== -1;
      var visible = categoryMatch && queryMatch;
      card.hidden = !visible;
      if (visible) shown += 1;
    });
    if (count) count.textContent = template.replace("{n}", String(shown));
    if (empty) empty.hidden = shown !== 0;
  }

  if (search) {
    search.hidden = false;
    search.addEventListener("input", render);
  }

  chips.forEach(function (chip) {
    chip.addEventListener("click", function () {
      active = chip.getAttribute("data-filter") || "all";
      chips.forEach(function (other) {
        other.setAttribute("aria-pressed", other === chip ? "true" : "false");
      });
      render();
    });
  });

  render();
})();
