export function registerServiceWorker() {
  globalThis.navigator?.serviceWorker?.register("/sw.js").catch(() => {});
}
