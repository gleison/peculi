(() => {
  "use strict";
  let theme = "dark";
  try {
    if (localStorage.getItem("peculi-theme") === "light") theme = "light";
  } catch {
    // Storage may be unavailable; the default remains usable without it.
  }
  document.documentElement.dataset.theme = theme;
})();
