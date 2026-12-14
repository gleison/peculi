(() => {
  "use strict";
  const focusContent = () => {
    const target = document.getElementById("error-summary")
      || document.getElementById("preview-status")
      || document.querySelector("#main-content h1");
    if (target) target.focus();
  };

  document.addEventListener("htmx:configRequest", (event) => {
    const token = document.querySelector('meta[name="csrf-token"]');
    if (token) event.detail.headers["X-CSRF-Token"] = token.content;
  });
  document.addEventListener("htmx:beforeSwap", (event) => {
    if (event.detail.xhr.status === 422 ||
        (event.detail.xhr.status === 409 &&
         event.detail.xhr.getResponseHeader("X-Peculi-Draft-Conflict") === "true")) {
      event.detail.shouldSwap = true;
      event.detail.isError = false;
    }
  });
  document.addEventListener("htmx:afterSwap", (event) => {
    if (event.target.id === "page-content") focusContent();
  });
  document.addEventListener("htmx:historyRestore", () => requestAnimationFrame(focusContent));
  window.addEventListener("pageshow", (event) => {
    if (event.persisted) focusContent();
  });

  document.addEventListener("DOMContentLoaded", () => {
    const toggle = document.getElementById("theme-toggle");
    const updateToggle = () => {
      const light = document.documentElement.dataset.theme === "light";
      toggle.setAttribute("aria-pressed", String(light));
      toggle.textContent = "Tema claro";
      toggle.setAttribute("aria-label", "Tema claro (ativar ou desativar)");
    };
    toggle.hidden = false;
    updateToggle();
    toggle.addEventListener("click", () => {
      const theme = document.documentElement.dataset.theme === "light" ? "dark" : "light";
      document.documentElement.dataset.theme = theme;
      updateToggle();
      try {
        localStorage.setItem("peculi-theme", theme);
      } catch {
        // Keep the in-memory choice when persistence is unavailable.
      }
    });
  });
})();
