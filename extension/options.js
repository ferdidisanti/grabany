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
