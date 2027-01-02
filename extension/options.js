const keys = ["ctrl", "alt", "shift"];
const $ = (id) => document.getElementById(id);
chrome.storage.sync.get({ ctrl: true, alt: true, shift: false, button: 2 }).then((v) => {
  keys.forEach((k) => ($(k).checked = v[k]));
  $("button").value = v.button;
});
document.addEventListener("change", () => {
  if (!keys.some((k) => $(k).checked)) {
    $("note").textContent = "Pick at least one key, or every click would download.";
    return;
  }
  chrome.storage.sync.set({ ...Object.fromEntries(keys.map((k) => [k, $(k).checked])), button: +$("button").value });
  $("note").textContent = "Saved.";
});
