// Runs in every frame. Detects the hotkey, works out which video or image was clicked,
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
  const ours = new WeakSet(); // our own buttons and panels, which those clicks are for
  const at = {}; // where the hotkey was used
  let box; // the progress message, if shown: {host, root}
  // "one" for the hotkey, "album" for the hotkey with Shift added (or left out, if it has Shift).
  const wanted = (e) => {
    if (!e.isTrusted || e.button !== hotkey.button || e.ctrlKey !== hotkey.ctrl || e.altKey !== hotkey.alt) return null;
    if (e.shiftKey === hotkey.shift) return "one";
    return hotkey.ctrl || hotkey.alt ? "album" : null; // never on a plain click
  };
  const kill = (e) => { e.preventDefault(); e.stopImmediatePropagation(); };

  // Holding the keys means a click is about to come, so the app can get ready.
  let warmed = 0;
  const warm = () => {
    if (!chrome.runtime?.id || Date.now() - warmed < 60_000) return;
    warmed = Date.now();
    chrome.runtime.sendMessage({ type: "warm" }).catch(() => {});
  };
  window.addEventListener("keydown", (e) => {
    if (e.isTrusted && !e.repeat && ["Control", "Alt", "Shift"].includes(e.key) && !e.getModifierState("AltGraph") &&
      (!hotkey.ctrl || e.ctrlKey) && (!hotkey.alt || e.altKey) && (hotkey.ctrl || hotkey.alt || e.shiftKey)) warm();
  }, true);

  function onDown(e) {
    const want = chrome.runtime?.id && wanted(e);
    if (!want) return; // no id: extension was reloaded
    kill(e);
    // Cancelling pointerdown normally prevents mousedown; if both arrive, act once.
    if (e.type === "mousedown" && Date.now() < swallowUntil) return;
    swallowUntil = Date.now() + 1500;
    Object.assign(at, { x: e.clientX, y: e.clientY });
    const found = inspect(e, want === "album");
    inlineBlobs(found.image).then(() => chrome.runtime.sendMessage({ type: "grab", ...found })).catch(() => {});
  }
  for (const t of ["pointerdown", "mousedown"]) window.addEventListener(t, onDown, true);
  for (const t of ["pointerup", "mouseup", "click", "auxclick", "contextmenu"])
    window.addEventListener(t, (e) => {
      if (e.isTrusted && Date.now() < swallowUntil && !ours.has(e.target)) kill(e);
    }, true);

  // ---------- finding the video ----------
  const shadowOf = (el) => {
    try { return el instanceof HTMLElement ? chrome.dom.openOrClosedShadowRoot(el) : null; }
    catch { return el.shadowRoot; }
  };
  const parentOf = (el) => el.parentElement || el.getRootNode()?.host || null;
  const http = (u) => { try { return /^https?:$/.test(new URL(u, location.href).protocol); } catch { return false; } };
  const abs = (u) => new URL(u, location.href).href;

  function allMedia(root, out = []) {
    for (const el of root.querySelectorAll("*")) {
      if (el.localName === "video" || el.localName === "img") out.push(el);
      const s = shadowOf(el);
      if (s) allMedia(s, out);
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

  let picked = null; // the element inspect() settled on
  function inspect(e, album) {
    const { clientX: x, clientY: y } = e;
    const stack = stackAt(x, y);
    const target = stack[0] || e.target;
    const media = allMedia(document);
    const videos = media.filter((el) => el.localName === "video");
    const under = (el) => {
      const r = el.getBoundingClientRect();
      return r.width > 0 && r.height > 0 && x >= r.left && x <= r.right && y >= r.top && y <= r.bottom;
    };
    const score = (v) => {
      const r = v.getBoundingClientRect();
      return (stack.includes(v) ? 4 : 0) + (v.paused ? 0 : 2) + (v.readyState > 0 ? 1 : 0) - (r.width * r.height) / 1e9;
    };
    let video = videos.filter(under).sort((a, b) => score(b) - score(a))[0];
    // Images that ignore the mouse are missing from the stack, so look for those too.
    const picture = pictureAt(stack, media.filter((el) => el.localName === "img" && !stack.includes(el) &&
      under(el) && el.checkVisibility() && getComputedStyle(el).pointerEvents === "none"));
    if (video && picture && coversVideo(picture.el, video, stack)) video = null;

    picked = video || picture?.el || null;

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
    if (album) {
      const post = permalink(video || picture?.el || target, link, !!video);
      return { source: sourceOf(video || picture?.el || target, post || link), album: [...new Set([post, link, location.href].filter((u) => u && http(u)))], frameUrl: location.href };
    }
    const image = video ? null : describeImage(picture, link, stack);
    const post = image ? picture && permalink(picture.el, link, false) : permalink(video || target, link, !!video);
    return {
      image,
      source: sourceOf(video || picture?.el || target, post || (image && image.tryLink ? link : null)),
      isGif: !!src && /\/tweet_video\/|\.gif\b|\.gifv?\?|giphy\.com|tenor\.com/.test(src),
      permalink: image ? videoLink(link, picture.el) : post,
      link,
      direct: src ? abs(src) : null,
      stream: video && streamOf(video),
      name: video ? nameOf(video) : "",
      iframe: !video && frame ? frame.src : null,
      frameUrl: location.href,
      hasVideo: !!video,
      duration: video && isFinite(video.duration) ? video.duration : 0,
      manyVideos: videos.filter((v) => v.offsetWidth > 200 && v.offsetHeight > 100).length > 1,
    };
  }

  // The stream a player is showing, on sites that say so in the page.
  function streamOf(video) {
    const id = /\/(?:amplify_video|ext_tw_video)_thumb\/(\d+)\//.exec(video.poster)?.[1];
    if (id) return { id }; // X: the background script knows the address
    for (let n = video; n; n = parentOf(n)) {
      const src = n.localName.startsWith("shreddit-player") && n.getAttribute("src");
      if (src) return /^https:\/\/v\.redd\.it\/[^?]+\.m3u8/.test(src) ? { url: src } : null;
    }
    return null;
  }

  // What the post around it says, where the site marks that clearly.
  function postOf(el) {
    let post = el;
    while (post && !post.matches("article, shreddit-post")) post = parentOf(post);
    const clean = (s) => (s || "").replace(/\s+/g, " ").trim().slice(0, 200);
    return {
      text: clean(post?.querySelector('[data-testid="tweetText"]')?.textContent || post?.getAttribute("post-title")),
      author: clean(post?.querySelector('[data-testid="User-Name"]')?.textContent.split("@")[0] || post?.getAttribute("author")),
    };
  }
  function nameOf(video) {
    const { text, author } = postOf(video);
    return (text ? (author ? `${author} - ${text}` : text) : document.title).replace(/\s+/g, " ").slice(0, 120);
  }
  // Where it came from, for the list of downloads.
  function sourceOf(el, page) {
    const { text, author } = postOf(el);
    return { page: page && http(page) ? page : location.href, title: text || (page ? el.alt || "" : "") || document.title, author };
  }

  // ---------- finding the image ----------
  function pictureAt(stack, extra) {
    const found = [];
    for (const el of [...stack, ...extra]) {
      let src = null;
      if (el.localName === "img") src = el.naturalWidth > 1 || !el.complete ? el.currentSrc || el.src : null;
      else if (el.localName === "image") src = el.href?.baseVal;
      else if (el.localName === "input" && el.type === "image") src = el.src;
      else if (el !== document.body && el !== document.documentElement)
        src = /url\("((?:[^"\\]|\\.)+)"\)/.exec(getComputedStyle(el).backgroundImage)?.[1].replace(/\\(.)/g, "$1");
      if (src && /^(https?|data|blob):/.test(abs(src))) found.push({ el, src: abs(src) });
    }
    // Skip small icons lying on top of a real picture.
    const big = ({ el }) => { const r = el.getBoundingClientRect(); return r.width >= 48 && r.height >= 48; };
    return found.find(big) || found[0] || null;
  }

  // A photo opened on top of a page can lie over a video. A poster or logo on a player doesn't count.
  function coversVideo(img, video, stack) {
    const i = stack.indexOf(img), v = stack.indexOf(video);
    if (i < 0 || (v >= 0 && v < i)) return false;
    const a = img.getBoundingClientRect(), b = video.getBoundingClientRect();
    const both = Math.max(0, Math.min(a.right, b.right) - Math.max(a.left, b.left)) *
      Math.max(0, Math.min(a.bottom, b.bottom) - Math.max(a.top, b.top));
    const A = a.width * a.height, B = b.width * b.height;
    return A > B / 4 && both / (A + B - both) < 0.6;
  }

  const IMAGE_FILE = /\.(jpe?g|png|gif|webp|avif|bmp|svg)$/i;

  function describeImage(picture, link, stack) {
    if (!picture) return null;
    const { el, src } = picture;
    const urls = [];
    const linkPath = link ? new URL(link).pathname : "";
    if (IMAGE_FILE.test(linkPath)) urls.push(link); // thumbnail linking to the full picture
    const sets = [el.srcset, ...(el.parentElement?.localName === "picture" ? [...el.parentElement.querySelectorAll("source")].map((s) => s.srcset) : [])];
    const sized = sets.filter(Boolean).flatMap((set) =>
      [...set.matchAll(/(\S+[^\s,])(?:\s+([\d.]+)([wx]))?\s*(?:,|$)/g)].map((m) => ({ url: abs(m[1]), size: (+m[2] || 1) * (m[3] === "w" ? 1 : 1000) })));
    sized.sort((a, b) => b.size - a.size);
    const shown = [sized[0]?.url, src].filter(Boolean);
    urls.push(...shown.flatMap(originals), ...shown);

    // Signs that a picture stands for a video: a play button, a running time, or the link's wording.
    const box = el.getBoundingClientRect();
    const near = stack.filter((n) => { const r = n.getBoundingClientRect(); return r.width * r.height <= box.width * box.height * 2; });
    const play = near.some((n) => /(^|[\s_-])(play|player|play-?(button|btn|icon))($|[\s_-])/i.test(`${n.getAttribute("class") || ""} ${n.id} ${n.getAttribute("aria-label") || ""}`));
    // The time may sit beside the link, but only trust it if this is the only picture there.
    let card = el;
    while (card && card.localName !== "a") card = parentOf(card);
    const time = card && [card, ...(card.parentElement?.querySelectorAll("img").length === 1 ? [card.parentElement] : [])]
      .some((c) => [...c.querySelectorAll("*")].some((n) => !n.children.length && /^\s*\d{1,2}(:\d{2}){1,2}\s*$/.test(n.textContent)));
    const worded = /(^|[/_-])(videos?|watch|clips?|movies?|episodes?|embed)([/_-]|$)/i.test(linkPath);
    const toFile = IMAGE_FILE.test(linkPath);
    const known = link && siteOf(new URL(link).hostname);
    return {
      urls: [...new Set(urls)],
      shown: [...new Set(urls)].indexOf(src), // which of them is on screen
      name: el.alt || document.title,
      looksVideo: !toFile && !known && (play || !!time || worded),
      tryLink: !!link && !toFile && !known,
      // Without a full-size address of our own, the app may find the original in the post.
      gallery: toFile || known || siteOf(location.hostname) || shown.flatMap(originals).length ? null : {
        urls: [...new Set([link, location.href].filter((u) => u && http(u)))],
        src: http(src) && !src.startsWith("data:") ? src : "",
        ratio: el.naturalWidth && el.naturalHeight ? el.naturalWidth / el.naturalHeight : box.width / box.height,
        link: link || "",
      },
    };
  }

  // Sites show shrunken copies; these are the addresses of the full-size ones.
  function originals(u) {
    if (!/^https?:/.test(u)) return [];
    const p = new URL(u), out = [];
    const h = p.hostname;
    if (h === "pbs.twimg.com" && p.pathname.startsWith("/media/")) { p.searchParams.set("name", "orig"); out.push(p.href); }
    else if (h === "pbs.twimg.com" && p.pathname.startsWith("/profile_images/")) out.push(u.replace(/_(normal|bigger|mini|x96|200x200|400x400)(?=\.\w+$)/, ""));
    else if (h === "preview.redd.it") out.push("https://i.redd.it/" + p.pathname.split("/").pop().replace(/^.*-v0-/, ""));
    else if (h === "i.pinimg.com") out.push(u.replace(/\.com\/[^/]+\//, ".com/originals/"));
    else if (/\.(googleusercontent|ggpht)\.com$/.test(h)) out.push(u.replace(/=[swh]\d[\w-]*$/, "=s0"));
    else if (h === "upload.wikimedia.org") out.push(u.replace(/\/thumb(\/.+)\/[^/]+$/, "$1"));
    else if (/^(media\d*|i)\.giphy\.com$/.test(h)) out.push(u.replace(/\/[^/]+\.(gif|webp)(\?.*)?$/, "/giphy.gif"));
    else if (/\/wp-content\/uploads\//.test(p.pathname)) out.push(u.replace(/-\d+x\d+(?=\.\w+$)/, ""));
    return out.filter((o) => o !== u);
  }

  // Only this page can read its own blob: addresses, so send the bytes themselves.
  async function inlineBlobs(image) {
    if (!image) return;
    image.urls = await Promise.all(image.urls.map(async (u) => {
      if (!u.startsWith("blob:")) return u;
      const blob = await (await fetch(u)).blob();
      return new Promise((ok, no) => {
        const r = new FileReader();
        r.onload = () => ok(r.result);
        r.onerror = () => no(r.error);
        r.readAsDataURL(blob);
      });
    }).map((p, i) => p.catch(() => image.urls[i])));
  }

  // ---------- finding a video's own page ----------
  // Feeds show many posts at one address, so find the clicked post's own URL.
  // `page`: when the address bar already names the video, trust it first.
  const SITES = [
    { host: /(^|\.)youtube(-nocookie)?\.com$/, re: /\/watch\?(?:.*&)?v=[\w-]{11}|\/shorts\/[\w-]{11}|\/embed\/[\w-]{11}/, page: true, within: "#movie_player, #shorts-player" },
    { host: /(^|\.)(x|twitter)\.com$/, re: /\/\w+\/status\/\d+/, still: /\/photo\/\d/, player: '[data-testid="videoPlayer"], [data-testid="videoComponent"]' },
    { host: /(^|\.)reddit\.com$/, re: /\/comments\/\w+/, attrs: ["permalink", "data-permalink"] },
    { host: /(^|\.)instagram\.com$/, re: /\/(?:p|tv|reels?)\/(?!audio)[\w-]{6,}/, page: true, still: /\/p\// },
    { host: /(^|\.)facebook\.com$/, re: /\/reel\/\d+|\/videos\/(?:[^/]+\/)?\d+|\/watch\/?\?(?:.*&)?v=\d+/, page: true,
      attrs: ["data-video-id"], make: (id) => "https://www.facebook.com/watch/?v=" + id },
    { host: /(^|\.)tiktok\.com$/, re: /\/@[\w.-]*\/video\/\d+/, page: true,
      id: /^xgwrapper-\d+-(\d+)/, make: (id) => "https://www.tiktok.com/@_/video/" + id },
  ];

  const siteOf = (host) => SITES.find((s) => s.host.test(host));
  const isPost = (site, u) => {
    try { const p = new URL(u, location.href); return site.host.test(p.hostname) && site.re.test(p.pathname + p.search); }
    catch { return false; }
  };

  // For a clicked image: the video it is a thumbnail of, on sites we know.
  function videoLink(link, el) {
    const here = siteOf(location.hostname);
    for (let n = el; here?.player && n; n = parentOf(n)) if (n.matches(here.player)) return permalink(el, link, true);
    const site = link && siteOf(new URL(link).hostname);
    return site && isPost(site, link) && !site.still?.test(link) ? link : null;
  }

  function permalink(el, link, hasVideo) {
    const site = siteOf(location.hostname);
    if (!site) return null;
    const hit = (u) => isPost(site, u);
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

  // For drag.js, which runs in the same frame.
  globalThis.grabany = { ours, at, warm, inspect, picked: () => picked, inlineBlobs, allMedia, stackAt, pictureAt, parentOf };

  // ---------- progress toast (top frame only) ----------
  if (window !== window.top) return;
  const ACTIONS = { resume: "Resume", again: "Save again", open: "Open", show: "Show in folder", move: "Move", undo: "Undo", retry: "Try again" };
  const toasts = new Map();

  function container() {
    if (box?.host.isConnected) return box;
    const host = document.createElement("div");
    ours.add(host);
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
      .done .f,.saved .f{background:#3fb871;width:100%}.error .b,.have .b{display:none}
      button{border:0;border-radius:6px;background:none;color:#b6bac3;cursor:pointer}
      button:hover{background:#363a43;color:#fff}
      button:focus-visible{outline:2px solid #5b8def}
      .x{position:absolute;top:8px;right:8px;width:24px;height:24px;font:16px/1 sans-serif}
      .a{display:flex;gap:6px;margin-top:10px}.a:empty{display:none}
      .a button{padding:5px 10px;background:#2b2e36;color:#f4f5f7;font:12px/1.4 "Segoe UI",system-ui,sans-serif}
      .a button:hover{background:#414652}`);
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
      t = { el, head: mk("div", "h", el), sub: mk("div", "s", el), fill: mk("div", "f", mk("div", "b", el)), acts: mk("div", "a", el) };
      // Stays while the mouse is on it.
      el.addEventListener("mouseenter", () => clearTimeout(t.timer));
      el.addEventListener("mouseleave", () => { if (t.final) t.timer = setTimeout(() => close(m.id), 3000); });
      const x = mk("button", "x", el);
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
    t.el.classList.toggle("saved", m.state === "saved");
    clearTimeout(t.timer);
    t.final = /^(done|have|error|note|paused)$/.test(m.state);
    t.x.title = t.final ? "Close" : "Cancel";
    if (m.state !== "note") for (const s of ["done", "have", "error"]) t.el.classList.toggle(s, m.state === s);
    if (!t.final && m.percent == null && m.state === "work" && t.acts.childElementCount) t.fill.style.width = 0; // trying again
    t.acts.replaceChildren(...(m.actions || []).filter((a) => a in ACTIONS).map((a) => {
      const b = document.createElement("button");
      b.textContent = ACTIONS[a];
      b.addEventListener("click", (e) => {
        if (e.isTrusted) chrome.runtime.sendMessage({ type: "act", id: m.id, action: a }).catch(() => {});
      });
      return b;
    }));
    if (t.final && !t.el.matches(":hover")) t.timer = setTimeout(() => close(m.id), m.state === "error" || m.state === "have" ? 15000 : 8000);
  }
  function close(id) {
    toasts.get(id)?.el.remove();
    toasts.delete(id);
    if (!toasts.size) { box?.host.remove(); box = null; }
  }
  chrome.runtime.onMessage.addListener((m) => { if (m.type === "toast") show(m); });
})();
