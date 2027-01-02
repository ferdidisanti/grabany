// Runs in every frame after content.js. Dragging a video or picture opens a panel
// (always in the top frame) with the folders it can be dropped on.
(() => {
  const { ours, at, warm, inspect, picked, inlineBlobs, stackAt, pictureAt, parentOf } = globalThis.grabany;
  const isTop = window === window.top;
  const DEFAULTS = { drag: "popup", theme: "system", home: "", folders: [] }; // drag: popup, bottom or off
  let settings = { ...DEFAULTS };
  const load = (area, keys) => chrome.storage[area].get(Object.fromEntries(keys.map((k) => [k, DEFAULTS[k]])))
    .then((v) => Object.assign(settings, v)).catch(() => {});
  load("sync", ["drag", "theme"]);
  load("local", ["home", "folders"]);
  chrome.storage.onChanged.addListener((c) => {
    for (const k in c) if (k in DEFAULTS) settings[k] = c[k].newValue ?? DEFAULTS[k];
  });
  const alive = () => !!chrome.runtime?.id && settings.drag !== "off"; // no id: extension was reloaded
  const send = (m) => chrome.runtime.sendMessage(m).catch(() => {});

  // ---------- making videos and covered pictures draggable ----------
  // Browsers only drag pictures and links. A video, or a picture under a transparent
  // layer, is made draggable while the mouse button is down on it.
  let made = null; // {el, before}
  const unmake = () => {
    if (!made) return;
    if (made.before === null) made.el.removeAttribute("draggable");
    else made.el.setAttribute("draggable", made.before);
    made = null;
  };

  window.addEventListener("pointerdown", (e) => {
    unmake();
    if (!e.isTrusted || !alive() || e.button !== 0 || e.pointerType !== "mouse" || e.ctrlKey || e.altKey || e.shiftKey || e.metaKey) return;
    const { clientX: x, clientY: y } = e;
    const stack = stackAt(x, y);
    const target = stack[0];
    if (!(target instanceof HTMLElement)) return;
    for (let n = target; n; n = parentOf(n)) {
      if (n.draggable || n.isContentEditable) return; // already draggable, or text being edited
      if (n.matches('input, textarea, select, button, [role="slider"], [role="button"], [draggable="false"]') && n.localName !== "video") return;
    }
    if (/grab|move|resize|text/.test(getComputedStyle(target).cursor)) return; // maps, sliders, selectable text
    const inside = (v) => { const r = v.getBoundingClientRect(); return x >= r.left && x <= r.right && y >= r.top && y <= r.bottom; };
    const video = stack.find((n) => n.localName === "video") || [...document.querySelectorAll("video")].find(inside);
    if (video) {
      // The bottom strip is where players have their time bar and volume.
      const r = video.getBoundingClientRect();
      if (r.width < 48 || y > r.bottom - Math.min(80, Math.max(48, r.height * 0.12))) return;
    } else {
      const picture = pictureAt(stack, []);
      if (picture?.el.localName !== "img" || target.textContent.trim()) return;
      // Pictures that slide or zoom under the finger already use this movement.
      for (let n = target; n && n !== document.body; n = parentOf(n))
        if (/none|pan/.test(getComputedStyle(n).touchAction)) return;
    }
    made = { el: target, before: target.getAttribute("draggable") };
    target.setAttribute("draggable", "true");
  }, true);
  for (const t of ["pointerup", "dragend"]) window.addEventListener(t, unmake, true);

  // ---------- the start and end of a drag ----------
  let current = null; // what is being dragged from this frame
  let forget;

  window.addEventListener("dragstart", (e) => {
    current = null;
    if (!e.isTrusted || !alive()) return;
    const source = e.composedPath()[0];
    if (!(source instanceof Element)) return; // selected text
    const own = made?.el === source;
    // Things a site moves around itself, such as cards on a board.
    if (!own && source.getAttribute("draggable") === "true" && !["img", "a"].includes(source.localName)) return;
    const found = inspect(e);
    const el = picked();
    if (!el || (!found.image && !found.hasVideo)) return;
    const r = el.getBoundingClientRect();
    if (r.width < 48 || r.height < 48) return;
    // A text link lying over a picture is only a link.
    if (!own && !source.contains(el) && source.textContent.trim()) return;
    if (own) {
      e.dataTransfer.effectAllowed = "copy";
      e.dataTransfer.setData("application/x-grabany", "1"); // text here could be dropped into the page
    }
    const { clientX: x, clientY: y } = e;
    setTimeout(() => { // changing the page during dragstart can end the drag
      if (e.defaultPrevented) return;
      clearTimeout(forget);
      current = found;
      warm();
      if (isTop) open(x, y);
      else send({ type: "drag-relay", top: true, message: { type: "drag-open" } });
    });
  }, true);

  window.addEventListener("dragend", () => {
    if (!current) return;
    if (isTop) hide();
    else send({ type: "drag-relay", top: true, message: { type: "drag-hide" } });
    forget = setTimeout(() => (current = null), 3000); // the drop may still be on its way here
  }, true);

  function dropped(where) {
    const found = current;
    current = null;
    if (found) inlineBlobs(found.image).then(() => send({ type: "grab", ...found, ...where }));
  }

  chrome.runtime.onMessage.addListener((m) => {
    if (m.type === "dropped") dropped(m.where);
    if (isTop && m.type === "drag-open") { current = null; open(); }
    if (isTop && m.type === "drag-hide" && !panel?.choosing) hide();
    if (isTop && m.type === "choose") open(at.x, at.y, { id: m.id, why: m.why });
  });

  // ---------- the panel ----------
  if (!isTop) return;
  let panel = null; // {host, root, hot}

  const nameOf = (dir) => (dir ? dir.split(/[\\/]/).filter(Boolean).pop() || dir : "Downloads");
  const node = (tag, cls, parent, text) => {
    const n = document.createElement(tag);
    n.className = cls;
    if (text) n.textContent = text;
    parent?.append(n);
    return n;
  };
  function icon(parent, size, ...paths) {
    const NS = "http://www.w3.org/2000/svg";
    const svg = document.createElementNS(NS, "svg");
    for (const [k, v] of Object.entries({ viewBox: "0 0 24 24", width: size, height: size, fill: "none", stroke: "currentColor",
      "stroke-width": size > 40 ? 0.9 : 1.6, "stroke-linecap": "round", "stroke-linejoin": "round" })) svg.setAttribute(k, v);
    for (const d of paths) {
      const p = document.createElementNS(NS, "path");
      p.setAttribute("d", d);
      svg.append(p);
    }
    parent.append(svg);
  }
  const FOLDER = "M3 7.5V18a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2V9a2 2 0 0 0-2-2h-7.2L9.6 4.6A2 2 0 0 0 8.2 4H5a2 2 0 0 0-2 2z";

  const CSS = `
    .p{--bg:#fffffff2;--fg:#1b1d22;--dim:#667080;--line:#d5d9e0;--hot:#2563eb;--tint:#2563eb1f;
       display:flex;box-sizing:border-box;overflow:hidden;border:1px solid var(--line);border-radius:14px;background:var(--bg);color:var(--fg);
       font:14px/1.4 "Segoe UI",system-ui,sans-serif;box-shadow:0 12px 40px #0006;backdrop-filter:blur(16px);user-select:none;animation:in .12s ease-out}
    .p.dark{--bg:#202226f2;--fg:#f4f5f7;--dim:#a4aab5;--line:#ffffff24;--hot:#5b8def;--tint:#5b8def33}
    @keyframes in{from{opacity:0;transform:scale(.97)}}
    @media (prefers-reduced-motion:reduce){.p{animation:none}}
    .p *{pointer-events:none}
    .p [data-to]{pointer-events:auto}
    .big{flex:1 1 50%;min-width:0;margin:14px;display:flex;flex-direction:column;align-items:center;justify-content:center;gap:4px;
         border:1.5px dashed var(--dim);border-radius:10px;text-align:center}
    .big b{font-weight:600;max-width:92%;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
    .big span,.none{color:var(--dim)}
    .side{flex:1 1 50%;min-width:0;display:flex;flex-direction:column;border-left:1px solid var(--line)}
    .list{flex:1;min-height:0;overflow:auto;pointer-events:auto!important;padding:8px;scrollbar-width:thin}
    .row{display:flex;align-items:center;gap:10px;padding:10px 12px;border-radius:8px}
    .row svg{flex:none}
    .row span{overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
    .none{height:100%;display:grid;place-items:center}
    .click [data-to]{cursor:pointer}
    .add{border-top:1px solid var(--line);border-radius:0;padding:14px 20px}
    .hot{background:var(--tint);color:var(--hot)}
    .big.hot{border-color:var(--hot);border-style:solid}
    .big.hot span{color:inherit}
    .bottom .big{flex-direction:row;gap:12px;margin:10px;flex:0 1 300px}
    .bottom .side{flex:1;flex-direction:row}
    .bottom .list{display:flex;align-items:center;gap:4px}
    .bottom .none{width:100%}
    .bottom .list .row{flex:none;max-width:200px;box-sizing:border-box}
    .bottom .add{border-top:0;border-left:1px solid var(--line)}`;

  // choosing: clicking picks a folder, instead of dropping on one.
  function open(x, y, choosing) {
    hide();
    const bottom = settings.drag === "bottom";
    const W = innerWidth, H = innerHeight;
    const w = bottom ? Math.min(W - 24, 1100) : Math.min(W - 24, 560), h = bottom ? 96 : Math.min(H - 24, 290);
    // Beside the pointer, never under it, so letting go early doesn't save anything.
    let left = (W - w) / 2, top = H - h - 16;
    if (!bottom && x !== undefined) {
      const gap = 40;
      const spots = [
        [x + gap, y - h / 2], [x - gap - w, y - h / 2], [x - w / 2, y + gap], [x - w / 2, y - gap - h],
      ].map(([l, t], i) => (i < 2 ? [l, Math.min(Math.max(12, t), H - h - 12)] : [Math.min(Math.max(12, l), W - w - 12), t]));
      [left, top] = spots.find(([l, t]) => l >= 12 && t >= 12 && l + w <= W - 12 && t + h <= H - 12) || [left, y > H / 2 ? 12 : top];
    }
    const host = document.createElement("div");
    ours.add(host);
    host.style.cssText = `all:initial;position:fixed;inset:auto;left:${left}px;top:${top}px;width:${w}px;height:${h}px;margin:0;padding:0;border:0;background:none;overflow:visible;z-index:2147483647`;
    host.popover = "manual";
    const root = host.attachShadow({ mode: "closed" });
    const sheet = new CSSStyleSheet();
    sheet.replaceSync(CSS);
    root.adoptedStyleSheets = [sheet];
    const dark = settings.theme === "dark" || (settings.theme !== "light" && matchMedia("(prefers-color-scheme: dark)").matches);
    const p = node("div", `p${dark ? " dark" : ""}${bottom ? " bottom" : ""}`, root);
    p.style.cssText = `width:${w}px;height:${h}px`;

    const big = node("div", "big", p);
    big.dataset.to = "folder";
    big.dataset.dir = settings.home;
    icon(big, bottom ? 40 : 96, FOLDER, "M12 10v6m-2.6-2.6L12 16l2.6-2.6");
    const words = node("div", "", big);
    words.style.cssText = "width:100%;min-width:0;display:grid;justify-items:center";
    node("b", "", words, nameOf(settings.home));
    node("span", "", words, !choosing ? "Drop here to save" : choosing.why === "move" ? "Move it here" : "Save it here");

    const side = node("div", "side", p), list = node("div", "list", side);
    const others = ["", ...settings.folders].filter((d) => d !== settings.home);
    for (const dir of others) {
      const row = node("div", "row", list);
      row.dataset.to = "folder";
      row.dataset.dir = dir;
      icon(row, 18, FOLDER);
      node("span", "", row, nameOf(dir));
    }
    if (!others.length) node("div", "none", list, "No other folders");
    const add = node("div", "row add", side);
    add.dataset.to = "pick";
    icon(add, 18, "M12 5v14M5 12h14");
    node("span", "", add, "Create or select folder");

    // Everything outside an open modal dialog ignores the mouse, so go inside it.
    ([...document.querySelectorAll("dialog:modal")].pop() || document.documentElement).append(host);
    try { host.showPopover(); } catch {}
    panel = { host, root, hot: null, choosing };
    if (choosing) p.classList.add("click");
  }

  function hide(where = null) {
    const choosing = panel?.choosing;
    panel?.host.remove();
    panel = null;
    if (choosing) send({ type: "chosen", id: choosing.id, where });
  }
  const zoneAt = (e) => (e.target === panel.host ? panel.root.elementFromPoint(e.clientX, e.clientY)?.closest("[data-to]") || null : null);
  const light = (zone) => {
    if (zone === panel.hot) return;
    panel.hot?.classList.remove("hot");
    zone?.classList.add("hot");
    panel.hot = zone;
  };
  const meant = (zone) => (zone.dataset.to === "pick" ? { pick: true } : { folder: zone.dataset.dir });

  // ---------- choosing with a click ----------
  let pressed = false;
  window.addEventListener("pointerdown", (e) => {
    if (!e.isTrusted) return;
    Object.assign(at, { x: e.clientX, y: e.clientY }); // to open the panel beside it
    if (!panel?.choosing) return;
    pressed = e.target === panel.host;
    if (!pressed) hide(); // a click beside it cancels
  }, true);
  window.addEventListener("click", (e) => {
    if (!panel?.choosing || !e.isTrusted || e.target !== panel.host) return;
    e.stopImmediatePropagation();
    const zone = pressed && zoneAt(e);
    if (zone) hide(meant(zone));
  }, true);
  window.addEventListener("keydown", (e) => {
    if (!panel?.choosing || !e.isTrusted || e.key !== "Escape") return;
    e.preventDefault();
    e.stopImmediatePropagation();
    hide();
  }, true);

  // Handled before the page sees them, so it can't interfere or upload the picture itself.
  for (const t of ["dragenter", "dragover", "dragleave", "drop"])
    window.addEventListener(t, (e) => {
      if (!panel || panel.choosing || !e.isTrusted) return;
      const over = e.target === panel.host;
      if (t === "dragleave" ? over : t !== "drop") {
        light(t === "dragleave" ? null : zoneAt(e));
      }
      if (!over) { if (t === "drop") hide(); return; }
      e.preventDefault();
      e.stopImmediatePropagation();
      const allowed = e.dataTransfer.effectAllowed;
      e.dataTransfer.dropEffect = !panel.hot && t !== "drop" ? "none" : /copy|all|uninit/i.test(allowed) ? "copy" : /link/i.test(allowed) ? "link" : "move";
      if (t !== "drop") return;
      const zone = panel.root.elementFromPoint(e.clientX, e.clientY)?.closest("[data-to]");
      hide();
      if (!zone) return;
      const where = meant(zone);
      if (current) dropped(where);
      else send({ type: "drag-relay", message: { type: "dropped", where } }); // dragged from another frame
    }, true);
  // No mouse movement is reported during a drag, so this means it ended unnoticed.
  window.addEventListener("pointermove", (e) => {
    if (!panel || !e.isTrusted) return;
    if (panel.choosing) light(zoneAt(e));
    else hide();
  }, true);
})();
