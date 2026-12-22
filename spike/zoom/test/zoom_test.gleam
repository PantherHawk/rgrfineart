import gleeunit
import gleeunit/should
import zoom/view.{Tile, View}

pub fn main() {
  gleeunit.main()
}

// A 4096x5120 image in a 400x500 box.
fn home() {
  view.fit(400.0, 500.0, 4096, 5120)
}

pub fn fit_shows_the_whole_image_test() {
  home().scale |> should.equal(400.0 /. 4096.0)
  home().x |> should.equal(0.0)
  home().y |> should.equal(0.0)
}

pub fn zoom_keeps_the_point_under_the_finger_test() {
  let v = view.zoom_at(home(), 200.0, 250.0, 4.0)
  // screen (200,250) was image (2048,2560) and still is
  { { 200.0 -. v.x } /. v.scale } |> should.equal(2048.0)
  { { 250.0 -. v.y } /. v.scale } |> should.equal(2560.0)
}

pub fn zoom_is_limited_test() {
  view.zoom_at(home(), 0.0, 0.0, 0.1).scale |> should.equal(home().scale)
  view.zoom_at(home(), 0.0, 0.0, 1000.0).scale |> should.equal(2.0)
}

pub fn pan_cannot_leave_the_image_test() {
  let v = view.zoom_at(home(), 200.0, 250.0, 4.0)
  view.pan(v, 10_000.0, 10_000.0).x |> should.equal(0.0)
  view.pan(v, -10_000.0, 0.0).x
  |> should.equal(400.0 -. 4096.0 *. v.scale)
}

pub fn level_follows_scale_and_pixel_density_test() {
  view.level_for(1.0, 1.0, 12) |> should.equal(12)
  view.level_for(0.5, 1.0, 12) |> should.equal(11)
  view.level_for(0.5, 2.0, 12) |> should.equal(12)
  view.level_for(0.3, 1.0, 12) |> should.equal(11)
  view.level_for(3.0, 1.0, 12) |> should.equal(12)
}

pub fn only_visible_tiles_are_requested_test() {
  let v = View(..home(), scale: 1.0, x: 0.0, y: 0.0)
  view.visible_tiles(v, 12, 12, 512)
  |> should.equal([Tile(12, 0, 0)])
  view.visible_tiles(View(..v, x: -500.0), 12, 12, 512)
  |> should.equal([Tile(12, 0, 0), Tile(12, 1, 0)])
}
