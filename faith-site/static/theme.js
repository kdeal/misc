// Use the same device preference as the no-script stylesheet.
const nightStyle = document.querySelector('link[href="/dark.css"]');
const nightColor = document.querySelector('meta[name="theme-color"][media]');
const systemDark = matchMedia(nightStyle.media);
const themeKey = "faith-theme";

function updateColors() {
  const mode = document.documentElement.dataset.theme;
  const dark = mode === "system" ? systemDark.matches : mode === "dark";
  const media = dark ? "all" : "not all";
  // Keep the active stylesheet in place when only the preference changes.
  if (nightStyle.media === media) return;
  nightStyle.media = media;
  nightColor.media = media;
}

function applyTheme(value) {
  const mode = value === "dark" || value === "light" ? value : "system";
  document.documentElement.dataset.theme = mode;
  updateColors();
  const select = document.getElementById("theme");
  if (select) select.value = mode;
}

function restoreTheme() {
  let mode = "system";
  try {
    mode = localStorage.getItem(themeKey);
  } catch {
    // Use the device setting when browser storage is unavailable.
  }
  applyTheme(mode);
}

restoreTheme();
systemDark.addEventListener("change", updateColors);
document.addEventListener("DOMContentLoaded", () => {
  const select = document.getElementById("theme");
  select.value = document.documentElement.dataset.theme;
  select.parentElement.hidden = false;
  select.addEventListener("change", () => {
    applyTheme(select.value);
    try {
      localStorage.setItem(themeKey, select.value);
    } catch {
      // The active page still works when browser storage is disabled.
    }
  });
});
window.addEventListener("storage", event => {
  if (event.key === themeKey || event.key === null) restoreTheme();
});
window.addEventListener("pageshow", event => {
  if (event.persisted) restoreTheme();
});
