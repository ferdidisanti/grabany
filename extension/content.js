// Runs in every frame. Detects the hotkey, works out which video was clicked,
// and (in the top frame) shows progress.
(() => {
  const DEFAULTS = { ctrl: true, alt: true, shift: false, button: 2 };
  let hotkey = DEFAULTS;
  chrome.storage.sync.get(DEFAULTS).then((v) => (hotkey = v)).catch(() => {});
  chrome.storage.onChanged.addListener((c) => {
    hotkey = { ...hotkey };
    for (const k in c) if (k in DEFAULTS) hotkey[k] = c[k].newValue ?? DEFAULTS[k];
  });

  // ---------- hotkey ----------
  let swallowUntil = 0;
  const matches = (e) =>
    e.isTrusted && e.button === hotkey.button &&
    e.ctrlKey === hotkey.ctrl && e.altKey === hotkey.alt && e.shiftKey === hotkey.shift;
  const kill = (e) => { e.preventDefault(); e.stopImmediatePropagation(); };

  function onDown(e) {
    if (!chrome.runtime?.id || !matches(e)) return; // no id: extension was reloaded
    kill(e);
    // Cancelling pointerdown normally prevents mousedown; if both arrive, act once.
    if (e.type === "mousedown" && Date.now() < swallowUntil) return;
    swallowUntil = Date.now() + 1500;
    chrome.runtime.sendMessage({ type: "grab", ...inspect(e) }).catch(() => {});
  }
  for (const t of ["pointerdown", "mousedown"]) window.addEventListener(t, onDown, true);
  for (const t of ["pointerup", "mouseup", "click", "auxclick", "contextmenu"])
    window.addEventListener(t, (e) => {
      if (e.isTrusted && Date.now() < swallowUntil) kill(e);
    }, true);

  // ---------- finding the video ----------
  const shadowOf = (el) => {
    try { return el instanceof HTMLElement ? chrome.dom.openOrClosedShadowRoot(el) : null; }
    catch { return el.shadowRoot; }
  };
  const parentOf = (el) => el.parentElement || el.getRootNode()?.host || null;
  const http = (u) => { try { return /^https?:$/.test(new URL(u, location.href).protocol); } catch { return false; } };
  const abs = (u) => new URL(u, location.href).href;

  function allVideos(root, out = []) {
    for (const el of root.querySelectorAll("*")) {
      if (el.localName === "video") out.push(el);
      const s = shadowOf(el);
      if (s) allVideos(s, out);
    }
    return out;
  }

  function stackAt(x, y, root = document, out = []) {
    for (const el of root.elementsFromPoint(x, y)) {
      if (out.includes(el)) continue;
      const s = shadowOf(el);
      if (s && s !== root) stackAt(x, y, s, out);
      out.push(el);
    }
    return out;
  }

  function inspect(e) {
    const { clientX: x, clientY: y } = e;
    const stack = stackAt(x, y);
    const target = stack[0] || e.target;
    const videos = allVideos(document);
    const score = (v) => {
      const r = v.getBoundingClientRect();
      return (stack.includes(v) ? 4 : 0) + (v.paused ? 0 : 2) + (v.readyState > 0 ? 1 : 0) - (r.width * r.height) / 1e9;
    };
    const video = videos.filter((v) => {
      const r = v.getBoundingClientRect();
      return r.width > 0 && r.height > 0 && x >= r.left && x <= r.right && y >= r.top && y <= r.bottom;
    }).sort((a, b) => score(b) - score(a))[0];

    // A link at the pointer (thumbnail, hover preview): what it opens is what was meant.
    let link = null;
    for (const start of [target, video]) {
      for (let el = start; el && !link; el = parentOf(el))
        if (el.localName === "a" && el.href && http(el.href)) link = el.href;
    }
    if (!link) link = stack.find((el) => el.localName === "a" && http(el.href))?.href || null;
    if (link && link.split("#")[0] === location.href.split("#")[0]) link = null;

    const src = video && [video.currentSrc, video.src, ...[...video.querySelectorAll("source")].map((s) => s.src)]
      .find((u) => u && http(u));
    const frame = stack.find((el) => el.localName === "iframe" && http(el.src));
    return {
      permalink: permalink(video || target, link, !!video),
      link,
      direct: src ? abs(src) : null,
      iframe: !video && frame ? frame.src : null,
      frameUrl: location.href,
      hasVideo: !!video,
      duration: video && isFinite(video.duration) ? video.duration : 0,
      manyVideos: videos.filter((v) => v.offsetWidth > 200 && v.offsetHeight > 100).length > 1,
    };
  }

  // Feeds show many posts at one address, so find the clicked post's own URL.
  // `page`: when the address bar already names the video, trust it first.
  const SITES = [
    { host: /(^|\.)youtube(-nocookie)?\.com$/, re: /\/watch\?(?:.*&)?v=[\w-]{11}|\/shorts\/[\w-]{11}|\/embed\/[\w-]{11}/, page: true, within: "#movie_player, #shorts-player" },
    { host: /(^|\.)(x|twitter)\.com$/, re: /\/\w+\/status\/\d+/ },
    { host: /(^|\.)reddit\.com$/, re: /\/comments\/\w+/, attrs: ["permalink", "data-permalink"] },
    { host: /(^|\.)instagram\.com$/, re: /\/(?:p|tv|reels?)\/(?!audio)[\w-]{6,}/, page: true },
    { host: /(^|\.)facebook\.com$/, re: /\/reel\/\d+|\/videos\/(?:[^/]+\/)?\d+|\/watch\/?\?(?:.*&)?v=\d+/, page: true,
      attrs: ["data-video-id"], make: (id) => "https://www.facebook.com/watch/?v=" + id },
    { host: /(^|\.)tiktok\.com$/, re: /\/@[\w.-]*\/video\/\d+/, page: true,
      id: /^xgwrapper-\d+-(\d+)/, make: (id) => "https://www.tiktok.com/@_/video/" + id },
  ];

  function permalink(el, link, hasVideo) {
    const site = SITES.find((s) => s.host.test(location.hostname));
    if (!site) return null;
    const hit = (u) => { try { const p = new URL(u, location.href); return site.host.test(p.hostname) && site.re.test(p.pathname + p.search); } catch { return false; } };
    if (link && hit(link)) return link;
    const here = hit(location.href) ? location.href : null;
    if (here && site.page && hasVideo) {
      let inside = !site.within;
      for (let n = el; n && !inside; n = parentOf(n)) inside = n.matches(site.within);
      if (inside) return here;
    }
    for (let n = el; n && n !== document.body; n = parentOf(n)) {
      for (const a of site.attrs || []) {
        const v = n.getAttribute(a);
        if (v) return site.make ? site.make(v) : abs(v);
      }
      const m = site.id?.exec(n.id);
      if (m) return site.make(m[1]);
      const found = [...new Set([...n.querySelectorAll("a[href]")].map((a) => a.href).filter(hit))];
      const post = n.localName === "article";
      // Many different posts inside: we have climbed past the clicked one.
      if (found.length) return post || found.length <= 3 ? found[0] : here;
      if (post) break;
    }
    return here;
  }

  // ---------- progress toast (top frame only) ----------
  if (window !== window.top) return;
  const toasts = new Map();
  let box;

  function container() {
    if (box?.host.isConnected) return box;
    const host = document.createElement("div");
    host.style.cssText = "all:initial;position:fixed;inset:auto 16px 16px auto;margin:0;padding:0;border:0;background:none;overflow:visible;z-index:2147483647";
    host.popover = "manual";
    const root = host.attachShadow({ mode: "closed" });
    const css = new CSSStyleSheet();
    css.replaceSync(`
      .t{box-sizing:border-box;width:320px;margin-top:8px;padding:12px 14px;border-radius:10px;background:#1b1d22;color:#f4f5f7;
         font:13px/1.4 "Segoe UI",system-ui,sans-serif;box-shadow:0 6px 24px #0007;position:relative}
      .h{font-weight:600;padding-right:24px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
      .s{color:#b6bac3;margin-top:2px;overflow-wrap:anywhere}
      .b{height:4px;margin-top:8px;border-radius:2px;background:#363a43;overflow:hidden}
      .f{height:100%;width:0;background:#5b8def;transition:width .2s}
      .done .f{background:#3fb871;width:100%}.error .b{display:none}
      button{position:absolute;top:8px;right:8px;width:24px;height:24px;border:0;border-radius:6px;background:none;color:#b6bac3;font:16px/1 sans-serif;cursor:pointer}
      button:hover{background:#363a43;color:#fff}`);
    root.adoptedStyleSheets = [css];
    document.documentElement.append(host);
    return (box = { host, root });
  }

  function show(m) {
    const { host, root } = container();
    let t = toasts.get(m.id);
    if (!t || !t.el.isConnected) {
      const mk = (tag, cls, parent) => { const n = document.createElement(tag); n.className = cls; parent.append(n); return n; };
      const el = mk("div", "t", root);
      t = { el, head: mk("div", "h", el), sub: mk("div", "s", el), fill: mk("div", "f", mk("div", "b", el)) };
      const x = mk("button", "", el);
      x.textContent = "×";
      x.title = "Cancel";
      x.addEventListener("click", (e) => {
        if (!e.isTrusted) return;
        if (!t.final) chrome.runtime.sendMessage({ type: "cancel", id: m.id }).catch(() => {});
        close(m.id);
      });
      t.x = x;
      toasts.set(m.id, t);
      // Re-show so the toast sits above a fullscreen player.
      try { host.hidePopover(); } catch {}
      try { host.showPopover(); } catch {}
    }
    if (m.title) t.head.textContent = m.title;
    t.sub.textContent = m.text || "";
    if (m.percent != null) t.fill.style.width = m.percent + "%";
    if (m.state === "done" || m.state === "error") {
      t.final = true;
      t.x.title = "Close";
      t.el.classList.add(m.state);
      setTimeout(() => close(m.id), m.state === "done" ? 6000 : 12000);
    }
  }
  function close(id) {
    toasts.get(id)?.el.remove();
    toasts.delete(id);
    if (!toasts.size) { box?.host.remove(); box = null; }
  }
  chrome.runtime.onMessage.addListener((m) => { if (m.type === "toast") show(m); });
})();
