const keys = ["ctrl", "alt", "shift"];
const $ = (id) => document.getElementById(id);
const radio = (name) => document.querySelector(`[name="${name}"]:checked`)?.value;

$("version").textContent = "v" + chrome.runtime.getManifest().version;

// ---------- selecting several ----------
chrome.commands.getAll().then((l) => ($("select-key").textContent = l.find((c) => c.name === "select")?.shortcut.replaceAll("+", " + ") || ""));
$("select").addEventListener("click", async () => {
  const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
  try {
    await chrome.tabs.sendMessage(tab.id, { type: "select" }, { frameId: 0 });
    window.close();
  } catch {
    $("select-key").textContent = "Not possible here. Reload the page?";
  }
});

// ---------- appearance ----------
const darkMode = matchMedia("(prefers-color-scheme: dark)");
function paint() {
  const theme = radio("theme") || "system";
  document.documentElement.classList.toggle("dark", theme === "dark" || (theme === "system" && darkMode.matches));
}
paint();
darkMode.addEventListener("change", paint);

// ---------- hotkey, dragging and appearance ----------
chrome.storage.sync.get({ ctrl: true, alt: true, shift: false, button: 2, drag: "popup", theme: "system", originals: true, logins: true, ask: false, quality: "best", subtitles: false }).then((v) => {
  keys.forEach((k) => ($(k).checked = v[k]));
  $("button").value = v.button;
  $("quality").value = v.quality;
  for (const name of ["drag", "theme"]) {
    const el = document.querySelector(`[name="${name}"][value="${v[name]}"]`);
    if (el) el.checked = true;
  }
  for (const id of switches) $(id).checked = v[id];
  notes();
  album();
  paint();
});

const switches = ["originals", "logins", "ask", "subtitles"];
function notes() {
  $("originals-note").textContent = $("originals").checked
    ? "Saves the picture at once, then replaces it if a larger one is found."
    : "Saves the picture as you see it, and nothing more.";
  $("ask-note").textContent = $("ask").checked
    ? "After the hotkey, click the folder you want."
    : "The hotkey and albums use the default folder.";
  $("logins-note").textContent = $("logins").checked
    ? "Only if a download fails without one. It is then tried again with your login."
    : "GrabAny never reads your logins. Private and members-only posts won't work.";
}

// Album saving is the hotkey with Shift switched the other way.
function album() {
  const on = keys.filter((k) => $(k).checked);
  if (!$("ctrl").checked && !$("alt").checked) {
    $("album").textContent = "Saving whole albums needs Ctrl or Alt in the hotkey.";
    return;
  }
  const other = on.includes("shift") ? on.filter((k) => k !== "shift") : [...on, "shift"];
  const names = other.map((k) => k[0].toUpperCase() + k.slice(1));
  $("album").textContent = `Whole album: ${[...names, $("button").selectedOptions[0].text].join(" + ")}`;
}

document.addEventListener("change", (e) => {
  const el = e.target;
  if (el.name === "folder") return chrome.storage.local.set({ home: el.value });
  if (el.name === "drag" || el.name === "theme") {
    paint();
    return chrome.storage.sync.set({ [el.name]: el.value });
  }
  if (el.id === "quality") return chrome.storage.sync.set({ quality: el.value });
  if (switches.includes(el.id)) {
    notes();
    return chrome.storage.sync.set({ [el.id]: el.checked });
  }
  if (keys.includes(el.id) && !keys.some((k) => $(k).checked)) {
    el.checked = true; // without a key, every click would download
    $("album").textContent = "The hotkey needs at least one key.";
    return;
  }
  album();
  chrome.storage.sync.set({ ...Object.fromEntries(keys.map((k) => [k, $(k).checked])), button: +$("button").value });
});

// ---------- folders ("" stands for Downloads) ----------
const make = (tag, props, ...children) => {
  const n = Object.assign(document.createElement(tag), props);
  n.append(...children);
  return n;
};
async function showFolders() {
  const { home, folders } = await chrome.storage.local.get({ home: "", folders: [] });
  $("folders").replaceChildren(...["", ...folders].map((dir) => {
    const name = dir ? dir.split(/[\\/]/).filter(Boolean).pop() || dir : "Downloads";
    const text = make("div", {}, make("b", { textContent: name }));
    if (dir) text.append(make("small", { textContent: dir, title: dir }));
    const row = make("div", { className: "folder" }, make("label", { className: "row" },
      make("input", { type: "radio", name: "folder", value: dir, checked: dir === home }),
      document.querySelector("#folder-icon").content.cloneNode(true), text, make("em", { textContent: "Default" })));
    if (dir) {
      const x = make("button", { className: "remove", textContent: "×", title: "Remove from this list. The folder itself is kept." });
      x.setAttribute("aria-label", `Remove ${name} from this list`);
      x.addEventListener("click", async () => {
        const now = await chrome.storage.local.get({ home: "", folders: [] });
        chrome.storage.local.set({ folders: now.folders.filter((f) => f !== dir), home: now.home === dir ? "" : now.home });
      });
      row.append(x);
    }
    return row;
  }));
}
showFolders();
chrome.storage.onChanged.addListener((_, area) => { if (area === "local") showFolders(); });

$("add").addEventListener("click", async () => {
  $("add").disabled = true;
  // The folder window takes the focus, which closes this popup; the choice is kept anyway.
  const m = await chrome.runtime.sendMessage({ type: "pick-folder" }).catch(() => null);
  $("add").disabled = false;
  if (m?.error) $("folder-note").textContent = m.error;
});

// ---------- new versions ----------
async function checkUpdate(now) {
  const u = await chrome.runtime.sendMessage({ type: "update", now }).catch(() => null);
  $("update").hidden = !u?.version;
  if (u?.version) {
    $("update").href = u.url;
    $("update").querySelector("b").textContent = `GrabAny ${u.version} is out`;
  }
  if (now) $("check").textContent = u?.version ? `Version ${u.version} is out` : !u || u.failed ? "Couldn't reach GitHub" : "You have the latest version";
}
$("check").addEventListener("click", () => checkUpdate(true));
checkUpdate();

// ---------- Pixiv, which needs a login of its own ----------
function showPixiv(m) {
  const on = m?.state === "connected", off = m?.state === "disconnected";
  $("pixiv-state").textContent = on ? "Connected. The access token is stored on this PC."
    : off ? "Not connected. You log in on Pixiv's own page; GrabAny never sees your password, but keeps an access token on this PC."
    : m?.text || "The GrabAny app didn't answer.";
  $("pixiv").textContent = on ? "Disconnect Pixiv" : "Connect Pixiv";
  $("pixiv").dataset.ask = on ? "pixiv-disconnect" : "pixiv-connect";
  $("pixiv").hidden = $("pixiv").disabled = false;
}
const ask = (type) => chrome.runtime.sendMessage({ type }).then(showPixiv, () => showPixiv());
$("pixiv").addEventListener("click", () => {
  $("pixiv").disabled = true;
  $("pixiv-state").textContent = "Working on it…";
  ask($("pixiv").dataset.ask);
});
ask("pixiv-status");
