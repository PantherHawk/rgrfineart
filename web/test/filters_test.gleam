//// Canonical URL encoding must match Go's catalog.Filter.Encode.

import rgr_web/filters.{Artist, Availability, Decade, Filter, Subject}

pub fn empty_encodes_to_nothing_test() {
  assert filters.to_query(filters.empty()) == ""
}

pub fn canonical_order_test() {
  let a =
    filters.empty()
    |> filters.toggle(Subject, "wpa")
    |> filters.toggle(Artist, "barnet-will")
    |> filters.toggle(Subject, "labor")
  assert filters.to_query(a) == "artist=barnet-will&subject=labor&subject=wpa"
}

pub fn toggle_twice_removes_test() {
  let f =
    filters.empty()
    |> filters.toggle(Decade, "1930s")
    |> filters.toggle(Decade, "1930s")
  assert f.decades == []
}

pub fn toggle_resets_page_test() {
  let f =
    Filter(..filters.empty(), page: 3)
    |> filters.toggle(Availability, "available")
  assert f.page == 1
  assert f.statuses == ["available"]
}

pub fn query_switches_to_relevance_test() {
  let f = filters.empty() |> filters.with_query("peggy bacon")
  assert f.sort == "relevance"
  assert filters.to_query(f) == "q=peggy+bacon"
}

pub fn round_trip_test() {
  let q =
    "artist=bacon-peggy&decade=1940s&page=2&q=drypoint&sort=-price&subject=rural-scenes"
  assert filters.to_query(filters.from_query(q)) == q
  assert filters.to_query(filters.from_query("?" <> q)) == q
}

pub fn unknown_keys_ignored_test() {
  assert filters.from_query("utm_source=bing&artist=barnet-will").artists
    == ["barnet-will"]
}

pub fn active_count_test() {
  let f =
    filters.empty()
    |> filters.toggle(Artist, "bacon-peggy")
    |> filters.toggle(Subject, "wpa")
    |> filters.with_query("x")
  assert filters.active_count(f) == 2
}
