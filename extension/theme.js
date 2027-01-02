// Light or dark, on GrabAny's own pages.
const darkMode = matchMedia("(prefers-color-scheme: dark)");
function paint(theme) {
  document.documentElement.classList.toggle("dark", theme === "dark" || (theme !== "light" && darkMode.matches));
}
const repaint = () => chrome.storage.sync.get({ theme: "system" }).then((v) => paint(v.theme));
paint();
repaint();
darkMode.addEventListener("change", repaint);
chrome.storage.onChanged.addListener((c) => { if (c.theme) repaint(); });
