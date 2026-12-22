import { mount as gleam } from "./zoom/gleam_viewer.mjs";
import { mount as osd } from "./zoom/osd_viewer.mjs";

const pick = location.hash.slice(1) || "gleam";
const out = document.getElementById("out");
const result = (window.result = { viewer: pick });
const show = () => {
  out.textContent = [
    result.sharp && `sharp after ${result.sharp} ms`,
    result.frames && `test: median ${result.median} ms, 95th ${result.p95} ms, slow frames ${result.slow}/${result.frames}`,
  ].filter(Boolean).join(" · ") || "loading…";
};
const onSharp = () => { if (!result.sharp) { result.sharp = Math.round(performance.now() - start); show(); } };

async function script(src) {
  await new Promise((ok, fail) => {
    const s = Object.assign(document.createElement("script"), { src, onload: ok, onerror: fail });
    document.head.append(s);
  });
}

if (pick !== "gleam") await script("openseadragon.min.js");
const start = 0; // both are timed from navigation
const box = document.getElementById("box");
const viewer = pick === "gleam" ? gleam(box, onSharp) : osd(box, onSharp, pick === "osd-canvas" ? "canvas" : ["webgl", "canvas"]);
show();

for (const a of document.querySelectorAll("nav a")) a.toggleAttribute("aria-current", a.hash === "#" + pick);
addEventListener("hashchange", () => location.reload());
document.getElementById("in").onclick = () => viewer.zoom(1.5);
document.getElementById("minus").onclick = () => viewer.zoom(1 / 1.5);
document.getElementById("home").onclick = () => viewer.home();

// The same 360-frame zoom and pan for every viewer; records time between frames.
document.getElementById("test").onclick = () => {
  viewer.home();
  const gaps = [];
  let n = 0, last;
  const step = (now) => {
    if (last) gaps.push(now - last);
    last = now;
    if (n < 120) viewer.zoom(1.022);
    else if (n < 240) viewer.pan(n < 180 ? -6 : 6, n % 60 < 30 ? -5 : 5);
    else viewer.zoom(1 / 1.022);
    if (++n < 360) return requestAnimationFrame(step);
    gaps.sort((a, b) => a - b);
    const q = (p) => +gaps[Math.floor(gaps.length * p)].toFixed(1);
    Object.assign(result, { frames: gaps.length, median: q(0.5), p95: q(0.95), slow: gaps.filter((g) => g > 25).length });
    show();
  };
  requestAnimationFrame(step);
};
