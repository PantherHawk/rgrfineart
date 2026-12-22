//// Pure pan, zoom and tile selection for a Deep Zoom pyramid.

import gleam/float
import gleam/int
import gleam/list

/// Screen position = image position * scale + (x, y), in CSS pixels.
pub type View {
  View(scale: Float, x: Float, y: Float, vw: Float, vh: Float, iw: Int, ih: Int)
}

pub type Tile {
  Tile(level: Int, col: Int, row: Int)
}

const max_scale = 2.0

fn min_scale(vw: Float, vh: Float, iw: Int, ih: Int) -> Float {
  float.min(vw /. int.to_float(iw), vh /. int.to_float(ih))
}

/// The whole image, centred.
pub fn fit(vw: Float, vh: Float, iw: Int, ih: Int) -> View {
  clamp(View(min_scale(vw, vh, iw, ih), 0.0, 0.0, vw, vh, iw, ih))
}

fn clamp_axis(offset: Float, box: Float, size: Float) -> Float {
  case size <=. box {
    True -> { box -. size } /. 2.0
    False -> float.clamp(offset, box -. size, 0.0)
  }
}

fn clamp(v: View) -> View {
  View(
    ..v,
    x: clamp_axis(v.x, v.vw, int.to_float(v.iw) *. v.scale),
    y: clamp_axis(v.y, v.vh, int.to_float(v.ih) *. v.scale),
  )
}

pub fn pan(v: View, dx: Float, dy: Float) -> View {
  clamp(View(..v, x: v.x +. dx, y: v.y +. dy))
}

/// Scale by `factor`, keeping the image point under (px, py) in place.
pub fn zoom_at(v: View, px: Float, py: Float, factor: Float) -> View {
  let low = min_scale(v.vw, v.vh, v.iw, v.ih)
  let scale = float.clamp(v.scale *. factor, low, float.max(low, max_scale))
  let k = scale /. v.scale
  clamp(
    View(..v, scale:, x: px -. { px -. v.x } *. k, y: py -. { py -. v.y } *. k),
  )
}

/// The smallest pyramid level that is still sharp on this screen.
pub fn level_for(scale: Float, dpr: Float, max_level: Int) -> Int {
  step(max_level, scale *. dpr)
}

fn step(level: Int, needed: Float) -> Int {
  case needed <=. 0.5 && level > 0 {
    True -> step(level - 1, needed *. 2.0)
    False -> level
  }
}

/// Tiles of `level` that intersect the box.
pub fn visible_tiles(
  v: View,
  level: Int,
  max_level: Int,
  tile: Int,
) -> List(Tile) {
  let shrink = int.bitwise_shift_left(1, max_level - level)
  // image pixels covered by one tile at this level
  let span = int.to_float(tile * shrink)
  let range = fn(offset: Float, box: Float, size: Int) {
    let first = float.max(0.0, { 0.0 -. offset } /. v.scale)
    let last = float.min(int.to_float(size), { box -. offset } /. v.scale)
    let from = float.truncate(first /. span)
    let to = float.truncate(float.ceiling(last /. span)) - 1
    case to >= from {
      True ->
        int.range(from, to + 1, [], fn(acc, i) { [i, ..acc] })
        |> list.reverse
      False -> []
    }
  }
  let cols = range(v.x, v.vw, v.iw)
  list.flat_map(range(v.y, v.vh, v.ih), fn(row) {
    list.map(cols, fn(col) { Tile(level, col, row) })
  })
}
