// WebSocket URL for an endpoint such as "ws/install", resolved against the
// page URL so it keeps any path prefix a reverse proxy serves the UI under.
// The router uses hash history, so the page path is always the app's base.
export function wsUrl(path, base = globalThis.location?.href) {
  const url = new URL(String(path).replace(/^\/+/, ""), base);
  url.protocol = url.protocol === "https:" ? "wss:" : "ws:";
  url.hash = "";
  return url.href;
}
