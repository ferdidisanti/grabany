const keys = ["ctrl", "alt", "shift"];
const $ = (id) => document.getElementById(id);
chrome.storage.sync.get({ ctrl: true, alt: true, shift: false, button: 2 }).then((v) => {
  keys.forEach((k) => ($(k).checked = v[k]));
  $("button").value = v.button;
  album();
});
// Album saving is the hotkey with Shift switched the other way.
function album() {
  $("album").textContent = !$("ctrl").checked && !$("alt").checked ? "Albums need Ctrl or Alt in the hotkey."
    : $("shift").checked ? "Leave out Shift to save a whole album." : "Add Shift to save a whole album.";
}
document.addEventListener("change", () => {
  album();
  if (!keys.some((k) => $(k).checked)) {
    $("note").textContent = "Pick at least one key, or every click would download.";
    return;
  }
  chrome.storage.sync.set({ ...Object.fromEntries(keys.map((k) => [k, $(k).checked])), button: +$("button").value });
  $("note").textContent = "Saved.";
});

// Pixiv is the one site that needs a login of its own.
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
