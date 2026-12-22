import { Ok, Error } from "../../gleam.mjs";

let timer;
let inflight;

export function fetchResults(query, done) {
  clearTimeout(timer);
  inflight?.abort();
  history.replaceState(null, "", query ? "?" + query : location.pathname);
  timer = setTimeout(async () => {
    inflight = new AbortController();
    const { signal } = inflight;
    try {
      const res = await fetch("/api/search?" + query, { signal, headers: { Accept: "application/json" } });
      const body = await res.text();
      if (!signal.aborted) done(res.ok ? new Ok(body) : new Error("status " + res.status));
    } catch (err) {
      if (!signal.aborted) done(new Error(String(err)));
    }
  }, 150);
}

export function reload() {
  location.reload();
}

export function setInput(value) {
  const input = document.getElementById("q");
  if (input) input.value = value;
}

/** Read the embedded state and empty the server-rendered copy of the view. */
export function takeState() {
  const root = document.querySelector("[data-island=search]");
  const state = document.getElementById("search-state");
  if (!root || !state) return new Error(undefined);
  root.replaceChildren();
  return new Ok(state.textContent);
}

export function watchInput(typed) {
  document.getElementById("q")?.addEventListener("input", (event) => typed(event.target.value));
}
