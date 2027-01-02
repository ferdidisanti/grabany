const HOST = "com.grabany.host";

// ---------- remember media each tab loads (for players that hide the URL) ----------
let media = null; // tabId -> [{url, kind, frameId}]
let saveTimer;
const loadMedia = async () => (media ??= (await chrome.storage.session.get("media")).media || {});
const saveMedia = () => {
  clearTimeout(saveTimer);
  saveTimer = setTimeout(() => chrome.storage.session.set({ media }), 300);
};

function kindOf(d) {
  const type = (d.responseHeaders?.find((h) => h.name.toLowerCase() === "content-type")?.value || "").toLowerCase();
  const path = d.url.split(/[?#]/)[0].toLowerCase();
  if (/mpegurl/.test(type) || path.endsWith(".m3u8")) return "stream";
  if (/dash\+xml/.test(type) || path.endsWith(".mpd")) return "stream";
  // Ignore stream segments: only whole files are useful.
  if (/\.(ts|m4s|m4a|aac)$/.test(path) || /mp2t/.test(type)) return null;
  if (d.type === "media" && type.startsWith("video/")) return "file";
  if (/\.(mp4|webm|mov|m4v)$/.test(path)) return "file";
  return null;
}

chrome.webRequest.onHeadersReceived.addListener(async (d) => {
  if (d.tabId < 0) return;
  const reset = d.type === "main_frame";
  const kind = reset ? null : kindOf(d);
  if ((!reset && !kind) || d.statusCode >= 400) return;
  const all = await loadMedia();
  if (reset) delete all[d.tabId];
  else {
    const list = (all[d.tabId] ||= []);
    if (list.some((m) => m.url === d.url)) return;
    list.push({ url: d.url, kind, frameId: d.frameId });
    if (list.length > 150) list.shift();
  }
  saveMedia();
}, { urls: ["http://*/*", "https://*/*"], types: ["main_frame", "xmlhttprequest", "media", "object", "other"] }, ["responseHeaders"]);

chrome.tabs.onRemoved.addListener(async (id) => { delete (await loadMedia())[id]; saveMedia(); });

// ---------- turning a click into things to try, best first ----------
function plan(c, seen, topUrl, frameId, originals) {
  const out = [];
  const referer = /^https?:/.test(c.frameUrl) ? c.frameUrl : topUrl;
  const add = (url, kind, extra) => {
    if (!/^https?:/i.test(url || "") || out.some((a) => a.url === url && a.kind === kind)) return;
    out.push({ url, kind, referer, ...extra });
  };
  if (c.album) return [{ kind: "album", url: "", urls: c.album }];
  if (c.image) {
    // A thumbnail stands for its video; otherwise the picture itself is wanted.
    if (c.permalink) add(c.permalink, "page", { single: true });
    else if (c.image.looksVideo) add(c.link || c.frameUrl, "page", { single: true });
    else if (c.image.tryLink && originals) add(c.link, "site", { single: true });
    if (c.image.gallery && originals) out.push({ kind: "gallery", url: "", ...c.image.gallery });
    // Without looking for originals: what is on screen, the rest only if that fails.
    const urls = originals ? c.image.urls : [c.image.urls[c.image.shown], ...c.image.urls.filter((_, i) => i !== c.image.shown)];
    out.push({ kind: "image", url: "", urls, name: c.image.name, referer });
    return out;
  }
  // The stream the page is playing needs no looking up.
  const stream = c.stream?.url || (c.stream?.id && seen.find((m) => m.kind === "stream" && m.url.includes(`/${c.stream.id}/`) && /\/pl\/[^/]+\.m3u8/.test(m.url))?.url);
  if (stream) add(stream, "stream", { duration: c.duration, name: c.name });
  if (c.isGif) add(c.direct, "direct"); // a post can hold several; this is the clicked one
  add(c.permalink, "page");
  add(c.link, "page");
  add(c.iframe, "page", { referer: topUrl });
  // Clicking a link means that link's video, not some other video on this page.
  if (!c.hasVideo && (c.link || c.permalink)) return out;

  if (c.manyVideos) add(c.direct, "direct");
  add(c.frameUrl, "site", { referer: topUrl }); // only sites yt-dlp specifically supports
  add(c.direct, "direct");
  // The clicked file is known, so anything else the page loaded is another video.
  if (c.direct && c.manyVideos) return out;
  const near = c.direct ? [] : [...seen.filter((m) => m.frameId === frameId), ...seen.filter((m) => m.frameId !== frameId)];
  for (const kind of ["stream", "file"])
    near.filter((m) => m.kind === kind).slice(0, 8).forEach((m) => add(m.url, "direct", { duration: c.duration, name: c.name }));
  add(c.frameUrl, "page", { referer: topUrl });
  if (frameId !== 0) add(topUrl, "page");
  return out;
}

// The site refused without a login. Cookies are only read now, and only if allowed.
async function lend(id) {
  const { urls, tabId } = jobs.get(id);
  const { logins } = await chrome.storage.sync.get({ logins: true });
  const cookies = logins ? await cookiesFor(urls, tabId).catch(() => []) : [];
  if (jobs.has(id)) port?.postMessage({ type: "cookies", id, cookies, off: !logins });
}

async function cookiesFor(urls, tabId) {
  const store = tabId && (await chrome.cookies.getAllCookieStores()).find((s) => s.tabIds.includes(tabId))?.id;
  const found = new Map();
  for (const url of urls)
    for (const c of await chrome.cookies.getAll({ url, ...(store && { storeId: store }) }).catch(() => []))
      found.set(c.domain + c.path + c.name, {
        domain: c.domain, hostOnly: c.hostOnly, path: c.path, secure: c.secure,
        expires: Math.floor(c.expirationDate || 0), name: c.name, value: c.value,
      });
  return [...found.values()];
}

// ---------- folders ----------
// "" stands for Downloads. home = the default folder, folders = the others to choose from.
const folderSettings = () => chrome.storage.local.get({ home: "", folders: [] });

// Sends one message over a connection of its own and resolves with the first answer.
function askApp(message) {
  return new Promise((resolve) => {
    const port = chrome.runtime.connectNative(HOST);
    port.onMessage.addListener((m) => { port.disconnect(); resolve(m); });
    port.onDisconnect.addListener(() => {
      void chrome.runtime.lastError;
      resolve({ state: "error", title: "No answer", text: "The GrabAny app didn't answer. Run GrabAny.exe again." });
    });
    port.postMessage(message);
  });
}

// Opens Windows' folder window and remembers the choice. Resolves with the path, "" if cancelled.
let picking = null; // one window at a time
function pickFolder() {
  return (picking ??= askApp({ type: "pick-folder", id: "folder" }).then(async (m) => {
    if (m.state === "error") throw new Error(m.text);
    const { folders } = await folderSettings();
    if (m.text && !folders.includes(m.text)) await chrome.storage.local.set({ folders: [...folders, m.text] });
    return m.text;
  }).finally(() => (picking = null)));
}

// ---------- talking to the Windows app ----------
let port = null;
let idle;
// The app stays connected for a while, so the next click doesn't wait for it to start.
function rest() {
  clearTimeout(idle);
  idle = setTimeout(() => { if (jobs.size) return rest(); port?.disconnect(); port = null; }, 10 * 60_000);
}
const jobs = new Map(); // id -> {tabId, click, from}, the downloads in progress. Without a tab if they are from before.
const past = new Map(); // the same for finished ones, with the path, for the buttons on the message

function toast(tabId, m) {
  if (!tabId) return;
  chrome.tabs.sendMessage(tabId, { type: "toast", ...m }, { frameId: 0 }).catch(() => {});
}

// The message of a download, or of the group it is in.
function tell(id, m) {
  const job = jobs.get(id);
  if (!job) return;
  if (job.group) job.group.state.set(id, m.percent || 0), showGroup(job.group);
  else toast(job.tabId, m);
}

async function finish(id, m) {
  const job = jobs.get(id);
  if (!job) return;
  const { tabId } = job;
  jobs.delete(id);
  if (job.group) return finishInGroup(job, id, m);
  past.set(id, { ...job, path: m.path, actions: m.actions || [] });
  if (past.size > 30) past.delete(past.keys().next().value);
  toast(tabId, m);
  rest();
  checkUpdate();
  if (m.state !== "paused") notify(tabId, m);
}

// For when the page isn't in view.
async function notify(tabId, m) {
  const tab = tabId && await chrome.tabs.get(tabId).catch(() => null);
  const win = tab && (await chrome.windows.get(tab.windowId).catch(() => null));
  if (!tab?.active || !win?.focused)
    chrome.notifications.create({ type: "basic", iconUrl: "icon.png", title: m.title || "GrabAny", message: m.text || "" });
}

function connect() {
  if (port) return port;
  const p = (port = chrome.runtime.connectNative(HOST));
  p.onMessage.addListener((m) => {
    if (m.state === "note" && past.has(m.id)) {
      const job = past.get(m.id);
      if (job.group) return noteInGroup(job.group, m);
      if (m.path) Object.assign(job, { path: m.path, actions: m.actions }); // moved
      return toast(job.tabId, m);
    }
    if (!jobs.has(m.id)) return;
    if (m.state === "login") return lend(m.id);
    if (m.state === "busy") return void jobs.delete(m.id); // finished, or still going on without the browser
    if (/^(done|have|error|paused)$/.test(m.state)) finish(m.id, m);
    else tell(m.id, m);
  });
  p.onDisconnect.addListener(() => {
    const err = chrome.runtime.lastError?.message || "";
    if (port === p) port = null;
    const text = /not found|forbidden/i.test(err)
      ? "The GrabAny app isn't installed. Run GrabAny.exe once, then try again."
      : "The GrabAny app stopped unexpectedly. " + err;
    for (const id of [...jobs.keys()]) finish(id, { id, state: "error", title: "Download failed", text, actions: ["retry"] });
  });
  return p;
}

// Goes on with a download that was paused or interrupted.
function resume({ id, urls }, tabId) {
  if (jobs.has(id)) return;
  const before = past.get(id);
  past.delete(id);
  jobs.set(id, { ...before, tabId: tabId || before?.tabId, urls });
  connect().postMessage({ type: "resume", id });
  rest();
}
// After the browser was closed on them, or crashed.
async function resumeAll() {
  const { jobs: list } = await askApp({ type: "jobs", id: "jobs" });
  for (const j of list || []) if (j.state === "stopped" || j.state === "waiting") resume(j);
}
chrome.runtime.onStartup.addListener(resumeAll);

chrome.runtime.onMessage.addListener((msg, sender) => {
  if (!sender.tab) return;
  const from = { tabId: sender.tab.id, private: sender.tab.incognito, url: sender.tab.url, frameId: sender.frameId };
  if (msg.type === "grab") grab(msg, from);
  if (msg.type === "grab-many") grabMany(msg.clicks, msg.folder, from);
  if (msg.type === "chosen") chosen(msg, sender.tab.id);
  if (msg.type === "act") act(msg.id, msg.action, sender.tab.id);
  if (msg.type === "warm") { connect().postMessage({ type: "warm" }); rest(); }
  // Dragging can start in one frame and end in another (see drag.js).
  if (msg.type === "drag-relay")
    chrome.tabs.sendMessage(sender.tab.id, msg.message, msg.top ? { frameId: 0 } : {}).catch(() => {});
  if (msg.type === "cancel" && groups.get(msg.id)?.tabId === sender.tab.id) cancelGroup(groups.get(msg.id));
  if (msg.type === "cancel" && jobs.get(msg.id)?.tabId === sender.tab.id) {
    port?.postMessage({ type: "cancel", id: msg.id });
    jobs.delete(msg.id);
    choices.get(msg.id)?.done(null);
  }
});

// A button on the message. The page's script only names the download, never a file.
function act(id, action, tabId) {
  const job = past.get(id);
  if (job?.tabId !== tabId || !job.actions.includes(action)) return;
  if (job.group) return actOnGroup(job, action);
  if (action === "retry" || action === "again") {
    past.delete(id);
    return grab({ ...job.click, again: job.click.again || action === "again" }, job.from, id);
  }
  if (action === "resume") return resume({ id, urls: job.urls }, tabId);
  if (action === "move") {
    return choose(id, tabId, "move").then((where) => {
      if (where && past.get(id) === job) connect().postMessage({ type: "move", id, path: job.path, dir: where.dir });
      rest();
    });
  }
  if (action === "undo") job.actions = [];
  connect().postMessage({ type: action, id, path: job.path });
  rest();
}

// Shows the folders on the page and resolves with {dir}, or null if none was chosen.
const choices = new Map(); // id -> {tabId, done}
function choose(id, tabId, why) {
  choices.get(id)?.done(null);
  return new Promise((resolve) => {
    const done = (v) => { if (choices.get(id)?.done === done) choices.delete(id); resolve(v); };
    choices.set(id, { tabId, done });
    chrome.tabs.sendMessage(tabId, { type: "choose", id, why }, { frameId: 0 }).catch(() => done(null));
  });
}
async function chosen({ id, where }, tabId) {
  const choice = choices.get(id);
  if (choice?.tabId !== tabId) return;
  if (!where) return choice.done(null);
  if (where.pick) {
    const dir = await pickFolder().catch(() => "");
    return choice.done(dir ? { dir } : null);
  }
  const { folders } = await folderSettings();
  choice.done(["", ...folders].includes(where.folder) ? { dir: where.folder } : null);
}
chrome.tabs.onRemoved.addListener((tabId) => { for (const c of [...choices.values()]) if (c.tabId === tabId) c.done(null); });

// ---------- several at once (see select.js) ----------
const groups = new Map(); // id -> the ones in progress

// ids: those of an earlier try, to go on with what it left.
function grabMany(clicks, folder, from, id = crypto.randomUUID(), ids = []) {
  if (!clicks.length) return;
  const group = { id, folder, from, tabId: from.tabId, total: clicks.length, state: new Map(), saved: [], have: [], failed: [], left: 0 };
  groups.set(id, group);
  toast(group.tabId, { id, state: "work", title: `Saving ${clicks.length}…`, text: "" });
  clicks.forEach((click, i) => grab({ ...click, folder, pick: false }, from, ids[i], group));
}

const some = (n, one, more) => `${n} ${n === 1 ? one : more}`;
const ended = (g) => g.saved.length + g.have.length + g.failed.length + g.left;
function showGroup(g) {
  if (!groups.has(g.id) || Date.now() - (g.shown || 0) < 150) return;
  g.shown = Date.now();
  const percent = (ended(g) * 100 + [...g.state.values()].reduce((a, b) => a + b, 0)) / g.total;
  toast(g.tabId, { id: g.id, state: "work", title: `Saving ${g.total}…`, text: `${ended(g)} of ${g.total} done`, percent });
}

function finishInGroup(job, id, m) {
  const g = job.group;
  g.state.delete(id);
  if (m.state === "done") g.saved.push(m), g.place = m.title;
  else if (m.state === "have") g.have.push(job.click);
  else if (m.state === "error") g.failed.push({ click: job.click, id }), g.reason = `${m.title}. ${m.text}`;
  else g.left++; // paused from the list
  if (ended(g) < g.total) return showGroup(g);
  groups.delete(g.id);
  const { saved, have, failed } = g;
  const parts = [have.length && `You already had ${have.length}`, failed.length && `${failed.length} failed${failed.length === 1 ? `: ${g.reason}` : ""}`, g.left && `${g.left} paused`];
  const actions = [failed.length && "retry", have.length && "again", saved.length && "show", saved.length && "undo"].filter(Boolean);
  const message = {
    id: g.id, state: saved.length ? "done" : have.length ? "have" : "error", percent: 100, actions,
    title: saved.length ? `${some(saved.length, "file", "files")} saved` : have.length ? "You already saved these" : "Nothing was saved",
    text: parts.filter(Boolean).join(" · ") || g.place,
  };
  past.set(g.id, { tabId: g.tabId, group: g, actions });
  if (past.size > 30) past.delete(past.keys().next().value);
  toast(g.tabId, message);
  notify(g.tabId, message);
  rest();
  checkUpdate();
}

function actOnGroup(job, action) {
  const g = job.group;
  if (action === "retry") past.delete(g.id), grabMany(g.failed.map((f) => f.click), g.folder, g.from, g.id, g.failed.map((f) => f.id));
  if (action === "again") past.delete(g.id), grabMany(g.have.map((c) => ({ ...c, again: true })), g.folder, g.from, g.id);
  if (action === "show") connect().postMessage({ type: "show", id: g.id, path: g.saved.at(-1).path });
  if (action === "undo") {
    job.actions = [];
    g.undo = { left: g.saved.length, failed: 0 };
    for (const m of g.saved) connect().postMessage({ type: "undo", id: g.id, path: m.path });
  }
  rest();
}
function noteInGroup(g, m) {
  if (!g.undo) return toast(g.tabId, m);
  if (m.title !== "Undone") g.undo.failed++;
  if (--g.undo.left) return;
  const n = g.saved.length - g.undo.failed;
  toast(g.tabId, { ...m, title: n ? "Undone" : "That didn't work", text: `${some(n, "file is", "files are")} in the Recycle Bin.${g.undo.failed ? ` ${g.undo.failed} couldn't be deleted.` : ""}` });
}
function cancelGroup(g) {
  groups.delete(g.id);
  for (const [id, job] of [...jobs]) if (job.group === g) { port?.postMessage({ type: "cancel", id }); jobs.delete(id); }
}

// Selecting starts from the popup or with a shortcut.
chrome.commands.onCommand.addListener((command, tab) => {
  if (command === "select" && tab?.id) chrome.tabs.sendMessage(tab.id, { type: "select" }, { frameId: 0 }).catch(() => {});
});

async function grab(click, from, id = crypto.randomUUID(), group) {
  const { tabId } = from;
  jobs.set(id, { tabId, click, from, group });
  tell(id, { id, state: "work", title: click.pick ? "Choose a folder…" : "Working on it…", text: "" });
  try {
    const { home, folders } = await folderSettings();
    const { ask } = await chrome.storage.sync.get({ ask: false });
    // Only folders you chose yourself; anything else goes to the default one.
    let dir = ["", ...folders].includes(click.folder) ? click.folder : home;
    if (ask && click.folder === undefined && !click.pick) {
      tell(id, { id, state: "work", title: "Choose a folder…", text: "" });
      const where = await choose(id, tabId, "save");
      if (!jobs.has(id)) return;
      if (!where) return finish(id, { id, state: "error", title: "Not saved", text: "No folder was chosen." });
      dir = where.dir;
      click = jobs.get(id).click = { ...click, folder: dir }; // not asked again when trying again
      tell(id, { id, state: "work", title: "Working on it…", text: "" });
    }
    if (click.pick) {
      dir = await pickFolder();
      if (!jobs.has(id)) return;
      if (!dir) return finish(id, { id, state: "error", title: "Not saved", text: "No folder was chosen." });
      tell(id, { id, state: "work", title: "Working on it…", text: "" });
    }
    const seen = (await loadMedia())[tabId] || [];
    const { originals, history, quality, subtitles } = await chrome.storage.sync.get({ originals: true, history: true, quality: "best", subtitles: false });
    const video = { maxHeight: +quality || 0, audio: quality === "sound", subtitles: subtitles ? navigator.languages : [] };
    const attempts = plan(click, seen, from.url, from.frameId, originals);
    if (!attempts.length) return finish(id, { id, state: "error", title: "Nothing here", text: "GrabAny couldn't find a video, image or GIF at that spot." });
    if (!jobs.has(id)) return; // cancelled meanwhile
    jobs.get(id).urls = attempts.flatMap((a) => a.urls || a.url).filter((u) => /^https?:/i.test(u));
    connect().postMessage({ type: "grab", id, dir, attempts, queue: !!group, ...video, history, again: click.again, private: from.private, source: click.source, userAgent: navigator.userAgent });
  } catch (e) {
    finish(id, { id, state: "error", title: "Download failed", text: String(e.message || e), actions: ["retry"] });
  }
}

// ---------- new versions ----------
const RELEASES = "https://github.com/ferdidisanti/grabany/releases/";
const newer = (a, b) => {
  const [x, y] = [a, b].map((v) => v.split(".").map(Number));
  for (let i = 0; i < 3; i++) if ((x[i] || 0) !== (y[i] || 0)) return (x[i] || 0) > (y[i] || 0);
  return false;
};

// Asks GitHub for the newest version, at most once a day unless told to. Resolves with it if it is newer than this one.
async function checkUpdate(now) {
  const mine = chrome.runtime.getManifest().version;
  let { update } = await chrome.storage.local.get({ update: { at: 0, version: mine } });
  let failed = false;
  if (now || Date.now() - update.at > 24 * 3600_000) {
    update = { ...update, at: Date.now() };
    try {
      const r = await fetch("https://api.github.com/repos/ferdidisanti/grabany/releases/latest", { credentials: "omit", cache: "no-store" });
      const version = /^v(\d+\.\d+\.\d+)$/.exec((await r.json()).tag_name)?.[1];
      if (version) update.version = version;
      else failed = true;
    } catch { failed = true; } // offline; tomorrow is fine too
    await chrome.storage.local.set({ update });
  }
  const version = newer(update.version, mine) ? update.version : null;
  chrome.action.setBadgeBackgroundColor({ color: "#2563eb" });
  chrome.action.setBadgeText({ text: version ? "new" : "" });
  chrome.action.setTitle({ title: version ? `GrabAny ${version} is out` : "GrabAny" });
  return { version, failed, url: RELEASES + (version ? "tag/v" + version : "") };
}
chrome.runtime.onStartup.addListener(() => checkUpdate());

// ---------- connecting a Pixiv account (see pixiv.go) ----------
let pixiv = null; // the login in progress: {port, tabId, sent}
const PIXIV_LOGIN = "https://app-api.pixiv.net/web/v1/login?";
const PIXIV_CALLBACK = "https://app-api.pixiv.net/web/v1/users/auth/pixiv/callback*";

// Asks the app over a connection of its own and resolves with its final answer.
function askPixiv(type) {
  return new Promise((resolve) => {
    const port = chrome.runtime.connectNative(HOST);
    let me = null;
    const end = (m) => {
      if (me && pixiv === me) pixiv = null;
      if (me?.tabId) chrome.tabs.remove(me.tabId).catch(() => {});
      port.disconnect();
      resolve(m);
    };
    if (type === "pixiv-connect") {
      pixiv?.cancel();
      me = pixiv = { port, cancel: () => end({ state: "error", title: "Pixiv not connected", text: "The login was cancelled." }) };
    }
    port.onMessage.addListener(async (m) => {
      if (m.state !== "open") return end(m);
      if (!m.text.startsWith(PIXIV_LOGIN)) return me?.cancel();
      const tab = await chrome.tabs.create({ url: m.text });
      if (pixiv === me) me.tabId = tab.id;
    });
    port.onDisconnect.addListener(() => {
      void chrome.runtime.lastError;
      end({ state: "error", title: "Pixiv not connected", text: "The GrabAny app didn't answer. Run GrabAny.exe again." });
    });
    port.postMessage({ type, id: "pixiv" });
  });
}

// Only looks at the tab opened above.
chrome.webRequest.onHeadersReceived.addListener((d) => {
  if (!pixiv || pixiv.sent || d.tabId !== pixiv.tabId) return;
  const code = new URL(d.url).searchParams.get("code");
  if (!code) return;
  pixiv.sent = true;
  pixiv.port.postMessage({ type: "pixiv-code", id: "pixiv", code });
}, { urls: [PIXIV_CALLBACK], types: ["main_frame"] });

chrome.tabs.onRemoved.addListener((id) => { if (pixiv?.tabId === id && !pixiv.sent) pixiv.cancel(); });

chrome.runtime.onMessage.addListener((msg, sender, reply) => {
  // Only GrabAny's own page may ask, not a website.
  if (!sender.url?.startsWith(chrome.runtime.getURL(""))) return;
  if (msg.type === "pick-folder") {
    pickFolder().then((path) => reply({ path }), (e) => reply({ error: e.message }));
    return true;
  }
  if (msg.type === "resume") return void resume(msg.job);
  if (msg.type === "update") {
    checkUpdate(msg.now).then(reply);
    return true;
  }
  if (!/^pixiv-(status|connect|disconnect)$/.test(msg.type)) return;
  askPixiv(msg.type).then((m) => {
    reply(m); // the popup is usually closed by the time a login ends
    if (msg.type === "pixiv-connect")
      chrome.notifications.create({ type: "basic", iconUrl: "icon.png", title: m.title || "GrabAny", message: m.text || "" });
  });
  return true;
});

// Make already-open tabs work right after installing.
chrome.runtime.onInstalled.addListener(async () => {
  checkUpdate();
  resumeAll();
  for (const t of await chrome.tabs.query({ url: ["http://*/*", "https://*/*"] }))
    chrome.scripting.executeScript({ target: { tabId: t.id, allFrames: true }, files: ["content.js", "select.js", "drag.js"] }).catch(() => {});
});
