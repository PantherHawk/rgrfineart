import gleam/dict
import gleam/json
import gleam/string
import rgr_web/admin/data

pub fn route_from_path_test() {
  assert data.route("/admin") == data.Dashboard
  assert data.route("/admin/") == data.Dashboard
  assert data.route("/admin/artworks") == data.Artworks
  assert data.route("/admin/artworks/new") == data.NewArtwork
  assert data.route("/admin/artists") == data.Artists
  assert data.route("/admin/inquiries") == data.Inquiries
  assert data.route("/admin/analytics") == data.Analytics
  assert data.route("/admin/people") == data.People
  assert data.route("/admin/nope") == data.Dashboard
}

pub fn artist_body_uses_numbers_or_null_test() {
  let form =
    dict.from_list([
      #("sort_name", "Marsh, Reginald"),
      #("display_name", "Reginald Marsh"),
      #("born", " 1898 "),
      #("died", ""),
    ])
  let assert Ok(body) = data.artist_body(form)
  let text = json.to_string(body)
  assert string.contains(text, "\"born\":1898")
  assert string.contains(text, "\"died\":null")
}

pub fn artist_body_rejects_a_year_that_is_not_a_number_test() {
  assert data.artist_body(dict.from_list([#("born", "c.1898")]))
    == Error("Born must be a year, such as 1898")
}

pub fn artwork_body_includes_subjects_and_the_one_still_being_typed_test() {
  let form = dict.from_list([#("title", "Bowery"), #("artist_id", "3")])
  let text =
    data.artwork_body(form, ["New York"], "Night", [])
    |> json.to_string
  assert string.contains(text, "\"artist_id\":3")
  assert string.contains(text, "\"subjects\":[\"New York\",\"Night\"]")
  assert string.contains(text, "\"status\":\"draft\"")
  assert string.contains(text, "\"framed\":false")
}

pub fn subjects_are_not_repeated_test() {
  assert data.add_subject(["New York"], " new york ") == ["New York"]
  assert data.add_subject(["New York"], "  ") == ["New York"]
  assert data.add_subject([], " Night ") == ["Night"]
}

pub fn report_decodes_into_tables_test() {
  let row = "[{\"label\":\"/\",\"views\":3,\"visitors\":2}]"
  let body =
    "{\"pages\":"
    <> row
    <> ",\"days\":[],\"works\":[],\"artists\":[],\"referrers\":[],\"misses\":[],\"countries\":[],\"devices\":[],\"bot_views\":4}"
  let assert Ok(#([pages, ..], 4)) = json.parse(body, data.report_decoder())
  let assert [row] = pages.rows
  assert row.cells == ["/", "3", "2"]
}
