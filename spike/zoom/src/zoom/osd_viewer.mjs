export function mount(box, onSharp, drawer) {
  const viewer = window.OpenSeadragon({
    element: box,
    drawer,
    showNavigationControl: false,
    maxZoomPixelRatio: 2,
    visibilityRatio: 1,
    constrainDuringPan: true,
    gestureSettingsTouch: { flickEnabled: false },
    tileSources: {
      width: 4096, height: 5120, tileSize: 512, minLevel: 8, maxLevel: 13,
      getTileUrl: (level, x, y) => `t/${level}/${x}_${y}.webp`,
    },
  });
  viewer.addHandler("open", () => {
    const item = viewer.world.getItemAt(0);
    item.addHandler("fully-loaded-change", (e) => e.fullyLoaded && onSharp());
  });
  const vp = () => viewer.viewport;
  return {
    zoom(f) { vp().zoomBy(f, vp().getCenter(true), true); vp().applyConstraints(true); },
    pan(dx, dy) { vp().panBy(vp().deltaPointsFromPixels(new window.OpenSeadragon.Point(-dx, -dy), true), true); vp().applyConstraints(true); },
    home() { vp().goHome(true); },
  };
}
