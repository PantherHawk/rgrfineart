// The browser half of the custom viewer: canvas, gestures and tile loading.
// All pan, zoom and tile-choice math is in view.gleam.
import * as view from "../../build/dev/javascript/zoom/zoom/view.mjs";

const IW = 4096, IH = 5120, TILE = 512, MAX = 13, MIN = 8, KEEP = 96;

export function mount(box, onSharp) {
  const canvas = document.createElement("canvas");
  box.append(canvas);
  const ctx = canvas.getContext("2d", { alpha: false });
  const dpr = window.devicePixelRatio || 1;
  const tiles = new Map(); // "level/col_row" -> { img, ready }, oldest first
  let v, queued = false;

  const resize = () => {
    const { width, height } = box.getBoundingClientRect();
    canvas.width = Math.round(width * dpr);
    canvas.height = Math.round(height * dpr);
    v = view.fit(width, height, IW, IH);
    draw();
  };

  function get(level, col, row, load) {
    const key = `${level}/${col}_${row}`;
    let tile = tiles.get(key);
    if (tile) {
      tiles.delete(key); // re-insert: most recently used goes last
    } else if (load) {
      tile = { img: new Image(), ready: false };
      tile.img.src = `t/${key}.webp`;
      tile.img.decode().then(() => { tile.ready = true; draw(); }, () => tiles.delete(key));
    } else return null;
    tiles.set(key, tile);
    if (tiles.size > KEEP) tiles.delete(tiles.keys().next().value);
    return tile;
  }

  function paint() {
    queued = false;
    ctx.fillStyle = "#222";
    ctx.fillRect(0, 0, canvas.width, canvas.height);
    const target = Math.max(MIN, view.level_for(v.scale, dpr, MAX));
    const wanted = [...view.visible_tiles(v, target, MAX, TILE)].map((t) => [t, get(target, t.col, t.row, true)]);
    const sharp = wanted.every(([, tile]) => tile.ready);
    const blit = (level, t, tile) => {
      const size = v.scale * 2 ** (MAX - level) * dpr; // device px per level px
      const x = v.x * dpr + t.col * TILE * size, y = v.y * dpr + t.row * TILE * size;
      // half a pixel of overlap hides seams
      ctx.drawImage(tile.img, x, y, tile.img.width * size + 0.5, tile.img.height * size + 0.5);
    };
    // Only while the target is loading: fill in from coarser cached tiles.
    if (!sharp) {
      for (let level = MIN; level < target; level++) {
        for (const t of view.visible_tiles(v, level, MAX, TILE)) {
          const tile = get(level, t.col, t.row, level === MIN);
          if (tile?.ready) blit(level, t, tile);
        }
      }
    }
    for (const [t, tile] of wanted) if (tile.ready) blit(target, t, tile);
    if (sharp) onSharp();
  }

  function draw() {
    if (!queued) { queued = true; requestAnimationFrame(paint); }
  }

  const fingers = new Map();
  const at = (e) => {
    const r = box.getBoundingClientRect();
    return [e.clientX - r.left, e.clientY - r.top];
  };
  const pinch = () => {
    const [a, b] = [...fingers.values()];
    return { x: (a[0] + b[0]) / 2, y: (a[1] + b[1]) / 2, d: Math.hypot(a[0] - b[0], a[1] - b[1]) };
  };
  canvas.addEventListener("pointerdown", (e) => { canvas.setPointerCapture(e.pointerId); fingers.set(e.pointerId, at(e)); });
  canvas.addEventListener("pointermove", (e) => {
    const was = fingers.get(e.pointerId);
    if (!was) return;
    const before = fingers.size === 2 ? pinch() : null;
    const now = at(e);
    fingers.set(e.pointerId, now);
    if (before) {
      const after = pinch();
      v = view.pan(view.zoom_at(v, before.x, before.y, after.d / before.d), after.x - before.x, after.y - before.y);
    } else v = view.pan(v, now[0] - was[0], now[1] - was[1]);
    draw();
  });
  for (const type of ["pointerup", "pointercancel"]) canvas.addEventListener(type, (e) => fingers.delete(e.pointerId));
  canvas.addEventListener("wheel", (e) => {
    e.preventDefault();
    v = view.zoom_at(v, ...at(e), Math.exp(-e.deltaY / 400));
    draw();
  }, { passive: false });
  addEventListener("resize", resize);
  resize();

  return {
    zoom(f) { v = view.zoom_at(v, v.vw / 2, v.vh / 2, f); draw(); },
    pan(dx, dy) { v = view.pan(v, dx, dy); draw(); },
    home() { v = view.fit(v.vw, v.vh, IW, IH); draw(); },
  };
}
