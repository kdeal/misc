if ("serviceWorker" in navigator) {
  navigator.serviceWorker.register("/sw.js").catch(console.error);
}

const install = document.querySelector("#install");
const dialog = document.querySelector("dialog");
const appleMobile = /iPhone|iPad|iPod/.test(navigator.userAgent) ||
  (navigator.platform === "MacIntel" && navigator.maxTouchPoints > 1);

let promptEvent;
install.hidden = navigator.standalone || matchMedia("(display-mode: standalone)").matches;

window.addEventListener("beforeinstallprompt", event => {
  event.preventDefault();
  promptEvent = event;
});

window.addEventListener("appinstalled", () => {
  install.hidden = true;
  dialog.close();
});

install.addEventListener("click", async () => {
  if (promptEvent) {
    const event = promptEvent;
    promptEvent = null;
    await event.prompt();
    return;
  }
  document.querySelector("#instructions").textContent = appleMobile
    ? "Open this page in Safari, tap Share, then choose Add to Home Screen and tap Add."
    : "Open your browser menu and choose Install app or Add to Home screen. If neither appears, try Chrome or Edge.";
  dialog.showModal();
});

const expand = document.querySelector("#expand");
if (expand) {
  const prayers = [...document.querySelectorAll(".rosary-prayers details")];
  const allOpen = () => prayers.every(prayer => prayer.open);
  function updateLabel() {
    expand.textContent = allOpen() ? "Collapse all" : "Expand all";
  }

  expand.hidden = false;
  expand.addEventListener("click", () => {
    const open = !allOpen();
    for (const prayer of prayers) prayer.open = open;
  });
  for (const prayer of prayers) prayer.addEventListener("toggle", updateLabel);
  updateLabel();
}
