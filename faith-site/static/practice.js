const choices = document.querySelector("#choices");
const session = document.querySelector("#session");
const heading = document.querySelector("h1");
const title = [...heading.childNodes];
const progress = document.querySelector("progress");
const count = document.querySelector("#count");
const prompt = document.querySelector("#prompt");
const passage = document.querySelector("#passage");
const advance = document.querySelector("#advance");
const hint = document.querySelector("#hint");
const retry = document.querySelector("#retry");
const whole = document.querySelector("#whole");
const wordIntervalMs = 450;

let phrases = [];
let index;
let stage;
let timer;
let repeated = false;

function stop() {
  clearInterval(timer);
  timer = undefined;
}

function render(nextStage) {
  stop();
  stage = nextStage;
  const full = index === phrases.length;
  const study = stage === "study";
  const recall = stage === "recall";
  const last = index === phrases.length - 1;
  // Practice each new phrase with the two that lead into it.
  const start = full ? 0 : Math.max(0, index - 2);
  const lines = phrases.slice(start, index + 1);

  progress.value = Math.min(index + 1, phrases.length);
  count.textContent = full ? "Whole prayer" : `Phrase ${index + 1} of ${phrases.length}`;
  if (study) {
    prompt.textContent = index ? "Read the phrases together." : "Read this phrase aloud.";
    advance.textContent = "Hide and recite";
  } else if (recall) {
    prompt.textContent = "Recite from memory. Tap a blank for a hint.";
    advance.textContent = "Show text";
  } else {
    prompt.textContent = "How did you do?";
    advance.textContent = full ? "Finish" : last ? "Try the whole prayer" : "Next phrase";
  }

  passage.replaceChildren();
  passage.classList.toggle("full", full);
  let number = 0;
  for (const [i, line] of lines.entries()) {
    const p = document.createElement("p");
    if (study && i < lines.length - 1) p.className = "learned";
    if (recall) {
      for (const text of line.split(/\s+/)) {
        const blank = document.createElement("button");
        blank.textContent = text;
        blank.setAttribute("aria-label", `Reveal word ${++number}`);
        blank.addEventListener("click", () => reveal(blank));
        p.append(blank, " ");
      }
    } else {
      p.textContent = line;
    }
    passage.append(p);
  }
  hint.hidden = !recall;
  hint.disabled = false;
  retry.hidden = study || recall;
  whole.hidden = !study;
  advance.focus({ preventScroll: true });
  window.scrollTo(0, 0);
}

function choose(event) {
  stop();
  const prayer = [...choices.querySelectorAll("[data-text]")].find(link => link.hash === location.hash);
  choices.hidden = !!prayer;
  session.hidden = !prayer;
  if (prayer) {
    heading.textContent = prayer.querySelector("span").textContent;
    phrases = prayer.dataset.text.split("\n");
    progress.max = phrases.length;
    index = 0;
    render("study");
  } else {
    heading.replaceChildren(...title);
    if (event) heading.focus({ preventScroll: true });
    window.scrollTo(0, 0);
  }
}

advance.addEventListener("click", () => {
  if (stage === "study") render("recall");
  else if (stage === "recall") render("check");
  else if (index === phrases.length) location.hash = "";
  else {
    index++;
    render(index === phrases.length ? "recall" : "study");
  }
});
retry.addEventListener("click", () => render("recall"));
whole.addEventListener("click", () => {
  index = phrases.length;
  render("recall");
});

function reveal(blank = passage.querySelector("button")) {
  if (!blank) return;
  const rect = blank.getBoundingClientRect();
  if (rect.top < 0 || rect.bottom > advance.getBoundingClientRect().top) {
    blank.scrollIntoView({ block: "center" });
  }
  blank.replaceWith(blank.textContent);
  if (!passage.querySelector("button")) {
    stop();
    hint.disabled = true;
  }
}

function hold() {
  repeated = false;
  timer = setInterval(() => {
    repeated = true;
    reveal();
  }, wordIntervalMs);
}
hint.addEventListener("pointerdown", event => {
  if (!event.isPrimary || event.button !== 0 || timer !== undefined) return;
  hint.setPointerCapture(event.pointerId);
  hold();
});
for (const name of ["pointerup", "pointercancel", "lostpointercapture", "blur"]) {
  hint.addEventListener(name, stop);
}
hint.addEventListener("contextmenu", event => event.preventDefault());
hint.addEventListener("click", event => {
  if (!repeated || event.detail === 0) reveal();
  repeated = false;
});
hint.addEventListener("keydown", event => {
  if (event.key !== " " && event.key !== "Enter") return;
  event.preventDefault();
  if (event.repeat || timer !== undefined) return;
  reveal();
  if (!hint.disabled) hold();
});
hint.addEventListener("keyup", event => {
  if (event.key === " " || event.key === "Enter") stop();
});
window.addEventListener("blur", stop);
window.addEventListener("pagehide", stop);
document.addEventListener("visibilitychange", stop);
window.addEventListener("hashchange", choose);
choose();
