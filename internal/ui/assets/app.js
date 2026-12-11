const root = document.documentElement;
const preview = document.querySelector("#preview");
function send(message) {
  if (window.chrome?.webview) window.chrome.webview.postMessage(message);
  else window.webkit?.messageHandlers.vitropaste.postMessage(JSON.stringify(message));
}
function receive(event) {
  if (event.name === "appearance") root.dataset.theme = event.payload ? "dark" : "light";
  window.htmx?.trigger(document.body, event.name, {value: event.payload});
}
window.addEventListener("vitropaste", e => receive(e.detail));
window.chrome?.webview?.addEventListener("message", e => receive(e.data));
root.dataset.theme = matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
if (preview) {
  new ResizeObserver(() => {
    const {x,y,width,height} = preview.getBoundingClientRect();
    send({action: "geometry", rect: {x,y,width,height}});
  }).observe(preview);
}
send({action:"ready"});
document.addEventListener("click", e => {
  const button = e.target.closest("button[data-action]");
  if (button) send({action:button.dataset.action, dark:root.dataset.theme !== "dark"});
});
document.addEventListener("keydown", e => { if (e.key === "Escape") send({action:"close"}); });
