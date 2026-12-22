import { Ok, Error } from "../../gleam.mjs";

export function takeRoot() {
  const root = document.getElementById("admin-app");
  if (!root) return new Error(undefined);
  root.replaceChildren();
  return new Ok(root.dataset.csrf);
}

export const path = () => location.pathname;
export const confirm = (question) => window.confirm(question);

async function send(url, options, done) {
  try {
    const res = await fetch(url, options);
    done(res.status, await res.text());
  } catch {
    done(0, "");
  }
}

export function request(method, url, body, csrf, done) {
  const headers = { Accept: "application/json", "X-CSRF-Token": csrf };
  if (body) headers["Content-Type"] = "application/json";
  send(url, { method, headers, body: body || undefined }, done);
}

export function upload(inputId, url, csrf, done) {
  const input = document.getElementById(inputId);
  const file = input?.files?.[0];
  if (!file) return;
  const data = new FormData();
  data.append("file", file);
  input.value = "";
  send(url, { method: "POST", headers: { Accept: "application/json", "X-CSRF-Token": csrf }, body: data }, done);
}
