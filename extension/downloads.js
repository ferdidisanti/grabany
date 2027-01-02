const $ = (id) => document.getElementById(id);
const make = (tag, props, ...children) => {
  const n = Object.assign(document.createElement(tag), props);
  n.append(...children);
  return n;
};
const icon = (...paths) => {
  const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  svg.setAttribute("viewBox", "0 0 24 24");
  for (const d of paths) svg.appendChild(document.createElementNS(svg.namespaceURI, "path")).setAttribute("d", d);
  return svg;
};
const FILE = ["M6 3h8l4 4v14H6z", "M14 3v4h4"];
const FOLDER = ["M3 7.5V18a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2V9a2 2 0 0 0-2-2h-7.2L9.6 4.6A2 2 0 0 0 8.2 4H5a2 2 0 0 0-2 2z"];

// ---------- a connection to the app for as long as this page is open ----------
let port = null, count = 0;
const waiting = new Map(); // id -> what to do with the answer
function ask(message) {
  if (!port) {
    const p = (port = chrome.runtime.connectNative("com.grabany.host"));
    p.onMessage.addListener((m) => { waiting.get(m.id)?.(m); waiting.delete(m.id); });
    p.onDisconnect.addListener(() => {
      void chrome.runtime.lastError;
      port = null;
      for (const done of waiting.values()) done({ state: "error" });
      waiting.clear();
    });
  }
  const id = "d" + ++count;
  return new Promise((done) => { waiting.set(id, done); port.postMessage({ ...message, id }); });
}

// ---------- the list ----------
const name = (path) => path.split(/[\\/]/).filter(Boolean).pop() || path;
const folder = (path) => name(path.replace(/[\\/][^\\/]*$/, ""));
const site = (page) => { try { return new URL(page).hostname.replace(/^www\./, ""); } catch { return ""; } };
const day = (t) => new Date(t * 1000).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });

// Thumbnails are only made for what is on screen.
const seen = new IntersectionObserver((list) => {
  for (const { isIntersecting, target } of list) {
    if (!isIntersecting) continue;
    seen.unobserve(target);
    ask({ type: "thumb", path: target.dataset.path }).then((m) => {
      if (!m.text?.startsWith("data:image/")) return;
      target.style.backgroundImage = `url("${m.text}")`;
      target.replaceChildren();
    });
  }
});

function row(e) {
  const li = make("li", { className: e.missing ? "missing" : "" });
  const pic = make("div", { className: "pic" }, icon(...(e.files ? FOLDER : FILE)));
  if (!e.missing && !e.files) { pic.dataset.path = e.path; seen.observe(pic); }
  const about = [e.author, e.title].filter((s) => s && !name(e.path).startsWith(s)).join(" · ");
  const what = make("div", { className: "what" }, make("b", { textContent: name(e.path), title: e.path }));
  if (about) what.append(make("span", { textContent: about, title: about }));
  if (/^https?:/.test(e.page)) what.append(make("a", { textContent: e.page.replace(/^https?:\/\/(www\.)?/, ""), href: e.page, target: "_blank", rel: "noreferrer", title: "Go to the page it came from" }));
  what.append(make("span", { textContent: [day(e.time), e.files ? `${e.files} files` : "", e.missing ? "moved or deleted" : folder(e.path)].filter(Boolean).join(" · ") }));
  const act = (text, title, f) => {
    const b = make("button", { textContent: text, title });
    b.addEventListener("click", f);
    return b;
  };
  const note = (m) => { if (m.state === "note") what.lastChild.textContent = `${m.title}. ${m.text}`; };
  const buttons = make("div", { className: "do" });
  if (!e.missing) {
    // Opening gives no answer if all went well.
    if (!e.files) buttons.append(act("Open", "", () => ask({ type: "open", path: e.path }).then(note)));
    buttons.append(act(e.files ? "Open folder" : "Show in folder", "", () => ask({ type: "show", path: e.path }).then(note)));
  }
  buttons.append(act("×", "Remove from this list. The file itself is kept.", () =>
    ask({ type: "history-remove", path: e.id }).then(() => { li.remove(); blank(); })));
  li.append(pic, what, buttons);
  return li;
}

let turn = 0;
async function load(more) {
  const mine = ++turn;
  const m = await ask({ type: "history", query: $("search").value, skip: more ? $("list").childElementCount : 0 });
  if (mine !== turn) return; // typed on meanwhile
  const rows = (m.items || []).map(row);
  more ? $("list").append(...rows) : $("list").replaceChildren(...rows);
  $("more").hidden = !m.more;
  blank(m.state === "error");
}
function blank(failed) {
  $("empty").hidden = $("list").childElementCount > 0;
  $("empty").textContent = failed ? "The GrabAny app didn't answer. Run GrabAny.exe again."
    : $("search").value.trim() ? "Nothing found." : "Nothing here yet. What you save from now on shows up here, with the page it came from.";
}

// ---------- in progress ----------
const STATES = { stopped: "Interrupted", paused: "Paused", waiting: "Waiting for the browser" };
const shownJobs = new Map(); // id -> how its row is updated

function jobRow(id) {
  let job;
  const title = make("b"), text = make("span"), fill = make("i"), bar = make("div", { className: "bar" }, fill);
  const go = make("button"), cancel = make("button", { textContent: "Cancel" });
  const li = make("li", {}, make("div", { className: "what" }, title, bar, text), make("div", { className: "do" }, go, cancel));
  go.addEventListener("click", async () => {
    go.disabled = true;
    if (job.state === "work") ask({ type: "job-pause", path: id });
    else await chrome.runtime.sendMessage({ type: "resume", job: { id, urls: job.urls } }); // there, as it can lend a login
    setTimeout(() => { go.disabled = false; loadJobs(); }, 700);
  });
  cancel.addEventListener("click", () => { li.remove(); shownJobs.delete(id); gone.add(id); ask({ type: "job-cancel", path: id }); });
  const update = (j) => {
    job = j;
    li.className = j.state === "work" ? "" : "still";
    title.textContent = title.title = j.title || j.page || "Download";
    text.textContent = [STATES[j.state], j.text].filter(Boolean).join(" · ") || "Starting…";
    text.title = j.text || "";
    bar.hidden = j.state === "failed";
    fill.style.width = (j.percent || 0) + "%";
    go.textContent = j.state === "work" ? "Pause" : j.state === "failed" ? "Try again" : "Resume";
    cancel.textContent = j.state === "failed" ? "Remove" : "Cancel";
  };
  return { li, update };
}

const gone = new Set(); // cancelled here
async function loadJobs() {
  const m = await ask({ type: "jobs" });
  const list = (m.jobs || []).filter((j) => !gone.has(j.id));
  let finished = false;
  for (const [id, r] of shownJobs) if (!list.some((j) => j.id === id)) { r.li.remove(); shownJobs.delete(id); finished = true; }
  for (const j of list.reverse()) { // the newest on top
    if (!shownJobs.has(j.id)) {
      shownJobs.set(j.id, jobRow(j.id));
      $("jobs").prepend(shownJobs.get(j.id).li);
    }
    shownJobs.get(j.id).update(j);
  }
  $("busy").hidden = !list.length;
  if (finished) load();
}
loadJobs();
setInterval(() => { if (!document.hidden) loadJobs(); }, 1000);

let typing;
$("search").addEventListener("input", () => { clearTimeout(typing); typing = setTimeout(load, 120); });
$("more").addEventListener("click", () => load(true));
$("clear").addEventListener("click", async () => {
  if (!confirm("Clear the whole list? Your files are kept.")) return;
  await ask({ type: "history-remove", path: "" });
  load();
});
chrome.storage.sync.get({ history: true }).then((v) => ($("keep").checked = v.history));
$("keep").addEventListener("change", () => chrome.storage.sync.set({ history: $("keep").checked }));
// Coming back to this page shows what was saved meanwhile.
document.addEventListener("visibilitychange", () => { if (!document.hidden && !$("list").querySelector(":hover")) load(); });
load();
