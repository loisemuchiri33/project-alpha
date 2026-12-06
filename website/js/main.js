(function () {
  const STORAGE_KEY = "zeni-theme"; // "light" | "dark" | "system"

  function systemPrefersDark() {
    return window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)").matches;
  }

  function resolveTheme(pref) {
    if (pref === "dark") return "dark";
    if (pref === "light") return "light";
    return systemPrefersDark() ? "dark" : "light";
  }

  function getStoredPref() {
    try {
      return localStorage.getItem(STORAGE_KEY) || "system";
    } catch (_) {
      return "system";
    }
  }

  function applyTheme(pref) {
    const resolved = resolveTheme(pref);
    const root = document.documentElement;
    root.classList.toggle("dark", resolved === "dark");
    root.style.colorScheme = resolved;
    const meta = document.querySelector('meta[name="theme-color"]');
    if (meta) meta.setAttribute("content", resolved === "dark" ? "#0B1220" : "#01579B");
    document.querySelectorAll("[data-theme-toggle]").forEach((btn) => {
      btn.setAttribute("aria-label", resolved === "dark" ? "Switch to light mode" : "Switch to dark mode");
      btn.setAttribute("title", resolved === "dark" ? "Light mode" : "Dark mode");
    });
    const navLogo = document.getElementById('navLogo');
    const footerLogo = document.getElementById('footerLogo');
    if (navLogo) navLogo.src = resolved === 'dark' ? 'assets/zeni-logo-blue.png' : 'assets/zeni-logo-blue.png';
    if (footerLogo) footerLogo.src = resolved === 'dark' ? 'assets/zeni-logo-blue.png' : 'assets/zeni-logo-blue.png';
  }

  // Apply early if this script runs late; head script handles FOUC
  applyTheme(getStoredPref());
  document.documentElement.classList.add("theme-ready");

  // Toggle cycles: system/light -> dark -> light (explicit)
  function toggleTheme() {
    const current = resolveTheme(getStoredPref());
    const next = current === "dark" ? "light" : "dark";
    try {
      localStorage.setItem(STORAGE_KEY, next);
    } catch (_) {}
    applyTheme(next);
  }

  document.addEventListener("click", (e) => {
    const btn = e.target.closest("[data-theme-toggle]");
    if (btn) {
      e.preventDefault();
      toggleTheme();
    }
  });

  // React to OS preference when user chose "system"
  if (window.matchMedia) {
    window.matchMedia("(prefers-color-scheme: dark)").addEventListener("change", () => {
      if (getStoredPref() === "system") applyTheme("system");
    });
  }

  // Mobile nav
  const nav = document.getElementById("nav");
  const toggle = document.getElementById("navToggle");
  if (toggle && nav) {
    toggle.addEventListener("click", () => nav.classList.toggle("open"));
  }

  document.querySelectorAll('a[href^="#"]').forEach((anchor) => {
    anchor.addEventListener("click", function (e) {
      const id = this.getAttribute("href");
      if (!id || id === "#") return;
      const target = document.querySelector(id);
      if (target) {
        e.preventDefault();
        target.scrollIntoView({ behavior: "smooth", block: "start" });
        if (nav) nav.classList.remove("open");
      }
    });
  });
})();
