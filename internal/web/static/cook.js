// Beside the stove: ingredients and steps to tick off, a screen that stays on,
// timers, and questions in a window over the recipe. What is ticked and the timers
// are kept on this phone, so a reload or a dead battery doesn't lose them.
"use strict";
(() => {
  const root = document.getElementById("cook");
  if (!root) return;
  const $ = (q, from) => (from || root).querySelector(q);
  const $$ = (q, from) => [...(from || root).querySelectorAll(q)];

  const key = "cook:" + root.dataset.key;
  let state = { ticks: [], done: [], timers: [] };
  try {
    state = Object.assign(state, JSON.parse(localStorage.getItem(key)));
    // Meals from before are over.
    for (const k of Object.keys(localStorage)) {
      const day = /^cook:(\d{4}-\d\d-\d\d)\//.exec(k);
      if (day && Date.now() - Date.parse(day[1]) > 4 * 864e5) localStorage.removeItem(k);
    }
  } catch { /* private window: it works, only not after a reload */ }
  const save = () => { try { localStorage.setItem(key, JSON.stringify(state)); } catch { /* as above */ } };

  // ---- what is on the screen
  let asking = false; // the window with questions is open
  const steps = () => $$(".step");
  // The step they are at: the one after the last that is done, or else the one
  // in front of them. 0: still at the ingredients.
  const at = () => {
    const all = steps().map((s) => Number(s.dataset.step));
    if (state.done.length) return Math.min(Math.max(...state.done) + 1, all.length);
    return steps().filter((s) => s.getBoundingClientRect().top < window.innerHeight * 0.55).length;
  };
  const show = () => {
    steps().forEach((s) => { s.classList.toggle("over", state.done.includes(Number(s.dataset.step))); });
    $$(".stephead label").forEach((l) => { l.hidden = false; });
    $$("[data-done]").forEach((b) => { b.checked = state.done.includes(Number(b.dataset.done)); });
    $$("[data-timer]").forEach((b) => { b.hidden = false; });
    $$("[data-tick]").forEach((b) => { b.checked = state.ticks.includes(b.dataset.tick); });
    $("#ask").hidden = !asking;
    $("#shut").hidden = false;
    $("#bubble").hidden = asking;
    $("#bubble").setAttribute("aria-expanded", asking);
    if (asking) $("#bubble").classList.remove("news");
    save();
  };
  const ask = (open) => {
    asking = open;
    show();
    if (open) toEnd(); else $("#bubble").focus({ preventScroll: true });
  };
  const toEnd = () => { const c = $("#chat"); c.scrollTop = c.scrollHeight; };
  // The keyboard covers the bottom of the page: stay above it.
  if (window.visualViewport) {
    const lift = () => { const v = window.visualViewport; $("#ask").style.bottom = Math.max(0, window.innerHeight - v.height - v.offsetTop) + "px"; };
    window.visualViewport.addEventListener("resize", lift);
    window.visualViewport.addEventListener("scroll", lift);
  }

  // ---- the screen stays on while this page is in front
  let lock = null;
  const awake = async () => {
    if (!("wakeLock" in navigator) || document.visibilityState !== "visible" || (lock && !lock.released)) return;
    try { lock = await navigator.wakeLock.request("screen"); } catch { /* battery saver: the phone decides */ }
  };
  document.addEventListener("visibilitychange", () => { awake(); tick(); });

  // ---- timers: kept by the time they end, so a sleeping phone doesn't slow them
  let sound = null;
  const allowSound = () => { // only a tap may switch it on
    try { sound = sound || new (window.AudioContext || window.webkitAudioContext)(); sound.resume(); } catch { /* no sound here */ }
  };
  const beep = () => {
    if (navigator.vibrate) navigator.vibrate([300, 150, 300]);
    if (!sound) return;
    for (const at of [0, 0.35, 0.7]) {
      const o = sound.createOscillator(), g = sound.createGain(), t = sound.currentTime + at;
      o.frequency.value = 880;
      g.gain.setValueAtTime(0.4, t);
      g.gain.exponentialRampToValueAtTime(0.001, t + 0.3);
      o.connect(g).connect(sound.destination);
      o.start(t);
      o.stop(t + 0.3);
    }
  };
  const clock = (s) => (s >= 3600 ? Math.floor(s / 3600) + ":" + String(Math.floor(s / 60) % 60).padStart(2, "0") : Math.floor(s / 60)) + ":" + String(s % 60).padStart(2, "0");
  const rows = new Map();
  const tick = () => {
    const box = $("#timers"), now = Date.now();
    for (const [id, row] of rows) if (!state.timers.some((t) => t.id === id)) { row.remove(); rows.delete(id); }
    for (const t of state.timers) {
      let row = rows.get(t.id);
      if (!row) {
        row = document.createElement("div");
        const time = document.createElement("b"), label = document.createElement("span"), stop = document.createElement("button");
        label.textContent = "Step " + t.step + ", " + t.label;
        stop.type = "button";
        stop.className = "small second";
        stop.addEventListener("click", () => { state.timers = state.timers.filter((x) => x.id !== t.id); save(); tick(); });
        row.append(time, label, stop);
        box.append(row);
        rows.set(t.id, row);
      }
      const left = Math.max(0, Math.ceil((t.ends - now) / 1000)), over = left === 0;
      row.children[0].textContent = over ? "Time!" : clock(left);
      row.children[2].textContent = over ? "OK" : "Stop";
      row.classList.toggle("done", over);
      // Every five seconds for two minutes, then it has been noticed or not.
      if (over && now - t.ends < 120000 && now - (t.rang || 0) > 5000) { t.rang = now; beep(); }
    }
  };
  setInterval(tick, 500);

  // ---- questions and changes: sent from here, and only the new parts are put in
  const trouble = (text) => { const p = $("#trouble"); p.textContent = text; p.hidden = !text; };
  let polling = 0;
  const put = (text) => {
    const page = new DOMParser().parseFromString(text, "text/html"), fresh = page.getElementById("cook");
    if (!fresh) throw new Error("not the page");
    const typed = $("#askform [name=text]"), had = typed && typed.value, before = $$(".turn.said").length;
    const focused = typed && document.activeElement === typed;
    // What they are reading stays where it is, also when lines above it change.
    const reads = $$(".step, #things li").findIndex((x) => x.getBoundingClientRect().bottom > 120), old = $$(".step, #things li")[reads];
    const mark = old && old.dataset.step, top = old && old.getBoundingClientRect().top;
    for (const id of ["things", "steps", "ask"]) $("#" + id).replaceWith(document.importNode($("#" + id, fresh), true));
    $(".cookhead").replaceWith(document.importNode($(".cookhead", fresh), true));
    const wrong = $("main > .error", page.body);
    trouble(wrong ? wrong.textContent : "");
    const input = $("#askform [name=text]");
    if (input && had) input.value = had;
    if (input && focused) input.focus();
    show();
    const same = mark && $(`[data-step="${mark}"]`);
    if (same) window.scrollBy(0, same.getBoundingClientRect().top - top);
    if (asking) toEnd(); else if ($$(".turn.said").length > before) $("#bubble").classList.add("news");
    wait();
  };
  const wait = () => {
    clearTimeout(polling);
    if (!$("#ask").hasAttribute("data-waiting")) return;
    polling = setTimeout(async () => {
      try {
        const r = await fetch(location.pathname, { cache: "no-store" });
        if (r.redirected && /\/login$/.test(r.url)) { location.reload(); return; }
        if (!r.ok) throw new Error(r.status);
        put(await r.text());
      } catch { wait(); }
    }, 2000);
  };
  root.addEventListener("submit", async (ev) => {
    const form = ev.target;
    if (!form.matches("[data-live]")) return;
    ev.preventDefault();
    const body = new URLSearchParams(new FormData(form));
    body.set("step", at());
    if (ev.submitter && ev.submitter.name) body.set(ev.submitter.name, ev.submitter.value);
    const asks = body.get("do") === "ask", input = asks && $("#askform [name=text]");
    if (asks && $("#ask").hasAttribute("data-waiting")) { ask(true); return; }
    $$("button", form).forEach((b) => { b.disabled = true; });
    trouble("");
    try {
      const r = await fetch(form.getAttribute("action"), { method: "POST", body });
      if (!r.ok) throw new Error((await r.text()).slice(0, 200));
      const text = await r.text();
      if (asks) { if (input && form.id === "askform") input.value = ""; asking = true; }
      put(text);
    } catch (e) {
      trouble(e instanceof TypeError ? "The planner can't be reached. Check the Wi-Fi, or Tailscale." : e.message || "That didn't work. Try again.");
      $$("button", form).forEach((b) => { b.disabled = false; });
    }
  });

  // Inside a dashboard, that closes the window around this page.
  const embedded = root.hasAttribute("data-embedded") && window.parent !== window;
  const tell = (what) => window.parent.postMessage("meals:" + what, "*"); // nothing in it to keep from anybody
  const leave = () => { if (embedded) tell("close"); else location.href = $(".close").href; };

  root.addEventListener("click", (ev) => {
    if (embedded && ev.target.closest(".close")) { ev.preventDefault(); leave(); return; }
    awake();
    allowSound();
    const timer = ev.target.closest("[data-timer]");
    if (ev.target.closest("#bubble")) ask(true);
    else if (ev.target.closest("#shut")) ask(false);
    else if (timer) {
      state.timers.push({ id: Date.now(), step: Number(timer.closest(".step").dataset.step), label: timer.dataset.label, ends: Date.now() + timer.dataset.timer * 1000 });
      save();
      tick();
    }
  });
  document.addEventListener("keydown", (ev) => { if (ev.key === "Escape" && asking) ask(false); });
  root.addEventListener("change", (ev) => {
    const t = ev.target.dataset.tick, step = Number(ev.target.dataset.done);
    if (step) {
      state.done = state.done.filter((x) => x !== step).concat(ev.target.checked ? [step] : []);
      show();
    }
    if (!t) return;
    state.ticks = state.ticks.filter((x) => x !== t).concat(ev.target.checked ? [t] : []);
    save();
  });

  // ---- while somebody is here, the model for questions stays loaded
  const here = $("#here");
  const present = () => {
    if (!here || (document.visibilityState !== "visible" && !state.timers.some((t) => t.ends > Date.now()))) return;
    fetch(here.getAttribute("action"), { method: "POST", body: new URLSearchParams(new FormData(here)) }).catch(() => { /* the next one may get through */ });
  };
  setInterval(present, 60000);
  document.addEventListener("visibilitychange", present);

  document.body.classList.add("scripted");
  $("#dims").hidden = "wakeLock" in navigator;
  if (embedded) tell("ready");
  show();
  tick();
  wait();
  awake();
  // Back again: to where they were.
  if (state.done.length && window.scrollY === 0) { const next = $(`[data-step="${at()}"]`); if (next) next.scrollIntoView(); }
})();
