// Beside the stove: one step at a time, a screen that stays on, timers, and
// questions without losing your place. What is ticked, the step and the timers
// are kept on this phone, so a reload or a dead battery doesn't lose them.
"use strict";
(() => {
  const root = document.getElementById("cook");
  if (!root) return;
  const $ = (q, from) => (from || root).querySelector(q);
  const $$ = (q, from) => [...(from || root).querySelectorAll(q)];

  const key = "cook:" + root.dataset.key;
  let state = { tab: "things", step: 1, ticks: [], timers: [] };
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
  const steps = () => $$(".step");
  const show = () => {
    const n = steps().length;
    state.step = Math.min(Math.max(state.step, 1), Math.max(n, 1));
    for (const t of ["things", "steps", "ask"]) {
      $("#" + t).hidden = t !== state.tab;
      $(`[data-tab=${t}]`).setAttribute("aria-selected", t === state.tab);
    }
    steps().forEach((s) => { s.hidden = Number(s.dataset.step) !== state.step; });
    $$("[data-timer]").forEach((b) => { b.hidden = false; });
    $$("[data-tick]").forEach((b) => { b.checked = state.ticks.includes(b.dataset.tick); });
    $$("[name=step]").forEach((i) => { i.value = started() ? state.step : 0; });
    const back = $("[data-go='-1']"), next = $("[data-go='1']");
    $(".cookbar").hidden = state.tab === "ask" || !n;
    back.hidden = state.tab === "things";
    back.textContent = state.step === 1 ? "Ingredients" : "Back";
    next.textContent = state.tab === "things" ? (started() ? "Back to step " + state.step : "Start cooking") : state.step === n ? "Done" : "Next";
    $("#where").hidden = state.tab !== "steps";
    $("#where").textContent = state.step + " / " + n;
    if (state.tab === "ask") $("[data-tab=ask]").classList.remove("news");
    save();
  };
  const started = () => state.begun === true;
  const go = (tab, step) => {
    const moved = tab !== state.tab || (step && step !== state.step);
    state.tab = tab;
    if (step) state.step = step;
    if (tab === "steps") state.begun = true;
    show();
    if (moved) window.scrollTo(0, 0);
    if (tab === "ask") toEnd();
  };
  const toEnd = () => { const last = $("#chat").lastElementChild; if (last) last.scrollIntoView({ block: "nearest" }); };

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
    for (const id of ["things", "steps", "ask"]) $("#" + id).replaceWith(document.importNode($("#" + id, fresh), true));
    $(".cookhead").replaceWith(document.importNode($(".cookhead", fresh), true));
    const wrong = $("main > .error", page.body);
    trouble(wrong ? wrong.textContent : "");
    const input = $("#askform [name=text]");
    if (input && had) input.value = had;
    if (input && focused) input.focus();
    show();
    if (state.tab === "ask") toEnd(); else if ($$(".turn.said").length > before) $("[data-tab=ask]").classList.add("news");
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
    if (ev.submitter && ev.submitter.name) body.set(ev.submitter.name, ev.submitter.value);
    const asks = body.get("do") === "ask", input = asks && $("#askform [name=text]");
    if (asks && $("#ask").hasAttribute("data-waiting")) { go("ask"); return; }
    $$("button", form).forEach((b) => { b.disabled = true; });
    trouble("");
    try {
      const r = await fetch(form.getAttribute("action"), { method: "POST", body });
      if (!r.ok) throw new Error((await r.text()).slice(0, 200));
      const text = await r.text();
      if (asks) { if (input && form.id === "askform") input.value = ""; state.tab = "ask"; }
      put(text);
    } catch (e) {
      trouble(e instanceof TypeError ? "The planner can't be reached. Is Tailscale on?" : e.message || "That didn't work. Try again.");
      $$("button", form).forEach((b) => { b.disabled = false; });
    }
  });

  root.addEventListener("click", (ev) => {
    awake();
    allowSound();
    const tab = ev.target.closest("[data-tab]"), move = ev.target.closest("[data-go]"), timer = ev.target.closest("[data-timer]");
    if (tab) go(tab.dataset.tab);
    else if (timer) {
      state.timers.push({ id: Date.now(), step: state.step, label: timer.dataset.label, ends: Date.now() + timer.dataset.timer * 1000 });
      save();
      tick();
      $("#timers").scrollIntoView({ block: "nearest" });
    } else if (move) {
      const n = Number(move.dataset.go);
      if (state.tab === "things") go("steps", started() ? state.step : 1);
      else if (n < 0 && state.step === 1) go("things");
      else if (n > 0 && state.step === steps().length) location.href = $(".close").href;
      else go("steps", state.step + n);
    }
  });
  root.addEventListener("change", (ev) => {
    const t = ev.target.dataset.tick;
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
  $(".tabs").hidden = false;
  show();
  tick();
  wait();
  awake();
})();
