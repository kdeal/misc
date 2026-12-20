const byId = id => document.getElementById(id);
const steps = JSON.parse(byId("rosary-steps").textContent);
const sets = JSON.parse(byId("mystery-sets").textContent);
const closingStart = steps.findIndex(step => step.Prayer === "hail-holy-queen");
const openingMedal = steps.find(step => step.Prayer === "glory-be").Spot;
const closingMedal = steps[closingStart].Spot;
const strand = document.querySelector(".strand");
const track = byId("track");
const picker = byId("picker");
const praying = byId("praying");
const words = byId("words");
const next = byId("next");
const skip = byId("skip");
const previous = byId("previous");
const resume = byId("resume");
const prayerToggle = byId("toggle-prayer");
const mysteryToggle = byId("toggle-mystery");

let set;
let position = 0;
let jump;

function highlightToday() {
  const day = new Date().getDay();
  const suggested = sets.find(item => item.Days.includes(day));
  for (const radio of picker.elements.set) {
    const today = radio.value === suggested.ID;
    radio.closest("label").querySelector(".today").hidden = !today;
    if (today && !picker.elements.set.value) radio.checked = true;
  }
}

function display(index) {
  position = index;
  const step = steps[position];
  const prayer = byId(step.Prayer);
  const closing = position >= closingStart;
  track.style.setProperty("--position", step.Spot);
  // Fade the marker lines while the other side of the loop passes them.
  const outbound = step.Spot - openingMedal;
  const returning = closingMedal - step.Spot;
  strand.classList.toggle("branched", [outbound, returning].some(d => d >= -1 && d <= 4));
  byId("decade").textContent = step.Decade ? `Decade ${step.Decade} of 5`
    : closing ? "Closing prayers" : "Opening prayers";
  byId("prayer-title").textContent = prayer.dataset.title.replace(/^The /, "");
  byId("bead-count").textContent = step.Count ? `${step.Count} of ${step.Decade ? 10 : 3}` : "";
  byId("mystery").textContent = step.Decade ? set.Mysteries[step.Decade - 1] : "";
  mysteryToggle.hidden = !step.Decade;

  for (const block of words.children) block.hidden = block !== prayer;
  byId("fatima").hidden = !step.Decade || step.Prayer !== "glory-be";
  words.scrollTop = 0;
  previous.disabled = position === 0;
  next.querySelector("span").textContent = position === steps.length - 1 ? "Finish" : "Next";
  jump = steps.findIndex((s, i) => i > position &&
    (s.Decade > step.Decade || i === closingStart));
  skip.hidden = jump < 0;
  skip.querySelector("span").textContent = step.Decade === 5 ? "Closing prayers"
    : step.Decade ? "Next decade" : "Skip to first decade";
}

function selectMysteries() {
  praying.hidden = true;
  picker.hidden = false;
  resume.hidden = !set;
  if (set) resume.textContent = "Resume " + set.Name + " Mysteries";
  highlightToday();
  window.scrollTo(0, 0);
}

function begin() {
  picker.hidden = true;
  praying.hidden = false;
  byId("change").querySelector("span").textContent = set.Name + " Mysteries";
  display(position);
  next.focus({ preventScroll: true });
  window.scrollTo(0, 0);
}

document.addEventListener("visibilitychange", () => {
  if (!document.hidden && !picker.hidden) highlightToday();
});
picker.addEventListener("submit", event => {
  event.preventDefault();
  set = sets.find(item => item.ID === picker.elements.set.value);
  position = 0;
  begin();
});
byId("change").addEventListener("click", selectMysteries);
resume.addEventListener("click", begin);
previous.addEventListener("click", () => display(position - 1));
next.addEventListener("click", () => {
  if (position < steps.length - 1) {
    display(position + 1);
  } else {
    set = null;
    selectMysteries();
  }
});
skip.addEventListener("click", () => display(jump));
prayerToggle.addEventListener("click", () => {
  words.hidden = !words.hidden;
  prayerToggle.setAttribute("aria-expanded", !words.hidden);
  prayerToggle.textContent = words.hidden ? "Show prayer" : "Hide prayer";
  words.scrollTop = 0;
});
mysteryToggle.addEventListener("click", () => {
  const mystery = byId("mystery");
  mystery.hidden = !mystery.hidden;
  mysteryToggle.textContent = mystery.hidden ? "Show mystery" : "Hide mystery";
  mysteryToggle.setAttribute("aria-expanded", !mystery.hidden);
});

// The strand follows a drag, then settles on at most one new prayer.
// Shared spots (such as the Creed and the opening sign) settle in place.
let drag;
strand.addEventListener("pointerdown", event => {
  if (!event.isPrimary || event.button !== 0) return;
  strand.setPointerCapture(event.pointerId);
  drag = { id: event.pointerId, y: event.clientY, pitch: track.getBoundingClientRect().height };
  strand.classList.add("dragging");
});
strand.addEventListener("pointermove", event => {
  if (event.pointerId !== drag?.id) return;
  const offset = Math.max(-drag.pitch, Math.min(drag.pitch, event.clientY - drag.y));
  strand.style.setProperty("--drag", offset + "px");
});
function endDrag(event) {
  if (event.pointerId !== drag?.id) return;
  const delta = event.clientY - drag.y;
  const advance = event.type === "pointerup" && Math.abs(delta) > drag.pitch * .4;
  drag = null;
  strand.classList.remove("dragging");
  strand.style.removeProperty("--drag");
  if (advance) {
    const index = position - Math.sign(delta);
    if (steps[index]) display(index);
  }
}
strand.addEventListener("pointerup", endDrag);
strand.addEventListener("pointercancel", endDrag);
strand.addEventListener("lostpointercapture", endDrag);
selectMysteries();
