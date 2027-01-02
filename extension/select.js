// Selecting several pictures and videos on a page, to save them together.
// Started from the popup or with a shortcut. Top frame only.
(() => {
  if (window !== window.top) return;
  const { ours, warm, inspect, picked, inlineBlobs, allMedia } = globalThis.grabany;
  const MOST = 300;
  let mode = null; // {host, root, items: Map, ...} while selecting

  const mk = (tag, cls, parent, text = "") => {
    const n = document.createElement(tag);
    n.className = cls;
    n.textContent = text;
    parent.append(n);
    return n;
  };
  const sourceNow = (el) => el.currentSrc || el.src || "";
  // The same thing gives the same key, also when the page has drawn it anew.
  const keyOf = (f) => JSON.stringify([f.image?.urls[f.image.shown] || null, f.permalink, f.direct, f.iframe]);
  const visible = (r) => r.width >= 1 && r.bottom > 0 && r.right > 0 && r.top < innerHeight && r.left < innerWidth;

  async function start() {
    if (mode) return stop();
    const host = document.createElement("div");
    ours.add(host);
    host.style.cssText = "all:initial;position:fixed;inset:0;width:100vw;height:100vh;margin:0;padding:0;border:0;background:none;overflow:visible;pointer-events:none;z-index:2147483647";
    host.popover = "manual";
    const root = host.attachShadow({ mode: "closed" });
    const css = new CSSStyleSheet();
    css.replaceSync(`
      .m,.o{position:fixed;box-sizing:border-box;pointer-events:none;border-radius:6px}
      .o{border:2px dashed #5b8def;box-shadow:0 0 0 1px #fff8}
      .m{border:3px solid #2563eb;box-shadow:0 0 0 1px #fff;background:#2563eb33}
      .m::after{content:"✓";position:absolute;top:6px;right:6px;width:22px;height:22px;border-radius:50%;background:#2563eb;color:#fff;
        font:700 14px/22px "Segoe UI",system-ui,sans-serif;text-align:center;box-shadow:0 0 0 2px #fff}
      .bar{position:fixed;top:12px;left:0;right:0;width:fit-content;margin:0 auto;box-sizing:border-box;max-width:calc(100vw - 24px);display:flex;flex-wrap:wrap;
        align-items:center;gap:8px;padding:8px 8px 8px 16px;border-radius:12px;background:#1b1d22;color:#f4f5f7;pointer-events:auto;
        font:13px/1.4 "Segoe UI",system-ui,sans-serif;box-shadow:0 6px 24px #0007}
      .n{margin-right:8px;min-width:150px;font-weight:600}
      button,select{border:0;border-radius:7px;padding:7px 12px;background:#2b2e36;color:#f4f5f7;font:inherit;cursor:pointer}
      select{max-width:160px;text-overflow:ellipsis}
      button:hover,select:hover{background:#414652}
      button:focus-visible,select:focus-visible{outline:2px solid #5b8def}
      .go{background:#2563eb;font-weight:600}.go:hover{background:#3b76f0}
      .go:disabled{background:#2b2e36;color:#8b909b;cursor:default}`);
    root.adoptedStyleSheets = [css];
    const marks = mk("div", "", root), over = mk("div", "o", root), bar = mk("div", "bar", root);
    bar.setAttribute("role", "toolbar");
    const count = mk("span", "n", bar);
    count.setAttribute("role", "status");
    const button = (cls, text, f) => {
      const b = mk("button", cls, bar, text);
      b.addEventListener("click", (e) => { if (e.isTrusted) f(); });
      return b;
    };
    button("", "Select all on screen", all);
    const where = mk("select", "", bar);
    where.title = "Where to save them";
    const go = button("go", "Save", save);
    button("", "Cancel", stop);
    mode = { host, root, marks, over, count, go, where, items: new Map(), hover: null };
    document.documentElement.append(host);
    host.showPopover();
    tell();
    follow();
    warm();
    const { home, folders } = await chrome.storage.local.get({ home: "", folders: [] });
    const name = (f) => f.split(/[\\/]/).filter(Boolean).pop() || "Downloads";
    for (const f of [home, ...["", ...folders].filter((f) => f !== home)]) {
      const o = mk("option", "", where, name(f));
      o.value = f;
      o.title = f;
    }
  }

  function stop() {
    mode?.host.remove();
    mode = null;
  }

  function tell(text) {
    const n = mode.items.size;
    mode.count.textContent = text || (n ? `${n} selected` : "Click what you want to save");
    mode.go.textContent = n ? `Save ${n}` : "Save";
    mode.go.disabled = !n;
  }

  // Keeps the marks on their pictures while the page scrolls and changes.
  function follow() {
    if (!mode) return;
    const place = (box, el, src) => {
      const r = el?.isConnected && (src === undefined || sourceNow(el) === src) ? el.getBoundingClientRect() : null;
      box.hidden = !r || !visible(r);
      box.style.display = box.hidden ? "none" : "";
      if (!box.hidden) Object.assign(box.style, { left: r.left + "px", top: r.top + "px", width: r.width + "px", height: r.height + "px" });
    };
    for (const i of mode.items.values()) place(i.mark, i.el, i.src);
    place(mode.over, mode.hover);
    requestAnimationFrame(follow);
  }

  // What is at this spot, as {found, el, key}, or null.
  function thingAt(x, y, target) {
    const found = inspect({ clientX: x, clientY: y, target }, false);
    const el = picked();
    if (!found.image && !found.hasVideo) return null;
    return { found, el, key: keyOf(found) };
  }
  function add({ found, el, key }) {
    if (mode.items.has(key) || mode.items.size >= MOST) return;
    mode.items.set(key, { found, el, src: sourceNow(el), mark: mk("div", "m", mode.marks) });
  }

  function all() {
    const before = mode.items.size;
    for (const el of allMedia(document)) {
      const r = el.getBoundingClientRect();
      if (r.width < 80 || r.height < 80 || !visible(r) || !el.checkVisibility({ opacityProperty: true, visibilityProperty: true })) continue;
      // The middle of the part that is on screen.
      const x = (Math.max(r.left, 0) + Math.min(r.right, innerWidth)) / 2, y = (Math.max(r.top, 0) + Math.min(r.bottom, innerHeight)) / 2;
      const thing = thingAt(x, y, el);
      if (thing?.el === el) add(thing);
    }
    tell(mode.items.size >= MOST ? `${MOST} is the most at once` : mode.items.size === before ? (before ? `Nothing new, ${before} selected` : "No pictures on screen") : "");
  }

  async function save() {
    const { items, where } = mode;
    const clicks = [...items.values()].map((i) => i.found);
    const folder = where.value;
    stop();
    for (const c of clicks) await inlineBlobs(c.image).catch(() => {});
    chrome.runtime.sendMessage({ type: "grab-many", clicks, folder }).catch(() => {});
  }

  // ---------- the mouse and keyboard, while selecting ----------
  const kill = (e) => { e.preventDefault(); e.stopImmediatePropagation(); };
  for (const t of ["pointerdown", "mousedown", "pointerup", "mouseup", "click", "dblclick", "auxclick", "dragstart"])
    window.addEventListener(t, (e) => {
      if (!mode || !e.isTrusted || ours.has(e.target) || e.button > 1) return;
      kill(e);
      if (t !== "click") return;
      const thing = thingAt(e.clientX, e.clientY, e.target);
      if (!thing) return tell("Nothing to save there");
      const had = mode.items.get(thing.key);
      if (had) {
        had.mark.remove();
        mode.items.delete(thing.key);
      } else add(thing);
      tell(!had && mode.items.size >= MOST ? `${MOST} is the most at once` : "");
    }, true);
  let due = false;
  window.addEventListener("mousemove", (e) => {
    if (!mode || due) return;
    due = true;
    requestAnimationFrame(() => {
      due = false;
      if (mode) mode.hover = ours.has(e.target) ? null : thingAt(e.clientX, e.clientY, e.target)?.el || null;
    });
  }, true);
  window.addEventListener("keydown", (e) => {
    if (!mode || !e.isTrusted || e.key !== "Escape") return;
    kill(e);
    stop();
  }, true);
  chrome.runtime.onMessage.addListener((m) => { if (m.type === "select") start(); });
})();
