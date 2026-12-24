//// Pure parts of the admin app: routes, decoding the API, and building the
//// request bodies from form fields.

import gleam/dict.{type Dict}
import gleam/dynamic/decode.{type Decoder}
import gleam/int
import gleam/json.{type Json}
import gleam/list
import gleam/option.{type Option, None, Some}
import gleam/string

pub type Route {
  Dashboard
  Artworks
  NewArtwork
  Artists
  Inquiries
  Analytics
  People
}

pub fn route(path: String) -> Route {
  case path {
    "/admin/artworks" -> Artworks
    "/admin/artworks/new" -> NewArtwork
    "/admin/artists" -> Artists
    "/admin/inquiries" -> Inquiries
    "/admin/analytics" -> Analytics
    "/admin/people" -> People
    _ -> Dashboard
  }
}

pub type Form =
  Dict(String, String)

pub fn field(form: Form, name: String) -> String {
  case dict.get(form, name) {
    Ok(v) -> v
    Error(_) -> ""
  }
}

/// The text fields of each form, as named by the API.
pub const artist_fields = [
  "sort_name", "display_name", "nationality", "born", "died", "bio",
]

pub const artwork_fields = [
  "title", "category", "medium", "date_text", "price", "status", "dimensions",
  "edition", "signed", "condition", "provenance", "refs", "notes",
]

fn year(form: Form, name: String, label: String) -> Result(Json, String) {
  case string.trim(field(form, name)) {
    "" -> Ok(json.null())
    text ->
      case int.parse(text) {
        Ok(n) -> Ok(json.int(n))
        Error(_) -> Error(label <> " must be a year, such as 1898")
      }
  }
}

pub fn artist_body(form: Form) -> Result(Json, String) {
  case year(form, "born", "Born"), year(form, "died", "Died") {
    Ok(born), Ok(died) ->
      Ok(
        json.object([
          #("sort_name", json.string(field(form, "sort_name"))),
          #("display_name", json.string(field(form, "display_name"))),
          #("nationality", json.string(field(form, "nationality"))),
          #("born", born),
          #("died", died),
          #("bio", json.string(field(form, "bio"))),
        ]),
      )
    Error(e), _ | _, Error(e) -> Error(e)
  }
}

pub fn add_subject(subjects: List(String), name: String) -> List(String) {
  let name = string.trim(name)
  let same = fn(s) { string.lowercase(s) == string.lowercase(name) }
  case name == "" || list.any(subjects, same) {
    True -> subjects
    False -> list.append(subjects, [name])
  }
}

pub type Image {
  Image(
    key: String,
    width: Int,
    height: Int,
    alt: String,
    lqip: String,
    url: String,
  )
}

pub fn artwork_body(
  form: Form,
  subjects: List(String),
  typing: String,
  images: List(Image),
) -> Json {
  let text =
    list.map(artwork_fields, fn(name) {
      let value = case name, field(form, name) {
        "status", "" -> "draft"
        _, v -> v
      }
      #(name, json.string(value))
    })
  let artist = case int.parse(field(form, "artist_id")) {
    Ok(id) -> id
    Error(_) -> 0
  }
  json.object(
    list.append(text, [
      #("artist_id", json.int(artist)),
      #("framed", json.bool(field(form, "framed") == "on")),
      #("subjects", json.array(add_subject(subjects, typing), json.string)),
      #("images", json.array(images, image_json)),
    ]),
  )
}

fn image_json(i: Image) -> Json {
  json.object([
    #("key", json.string(i.key)),
    #("width", json.int(i.width)),
    #("height", json.int(i.height)),
    #("alt", json.string(i.alt)),
    #("lqip", json.string(i.lqip)),
    #("url", json.string(i.url)),
  ])
}

pub fn image_decoder() -> Decoder(Image) {
  use key <- decode.field("key", decode.string)
  use width <- decode.field("width", decode.int)
  use height <- decode.field("height", decode.int)
  use alt <- decode.field("alt", decode.string)
  use lqip <- decode.field("lqip", decode.string)
  use url <- decode.field("url", decode.string)
  decode.success(Image(key:, width:, height:, alt:, lqip:, url:))
}

/// An artist or artwork loaded into a form.
pub type Record {
  Record(id: Int, form: Form, subjects: List(String), images: List(Image))
}

fn texts(names: List(String), then: fn(Form) -> Decoder(a)) -> Decoder(a) {
  list.fold(names, decode.success([]), fn(acc, name) {
    use pairs <- decode.then(acc)
    use value <- decode.optional_field(name, "", decode.string)
    decode.success([#(name, value), ..pairs])
  })
  |> decode.then(fn(pairs) { then(dict.from_list(pairs)) })
}

pub fn artist_decoder() -> Decoder(Record) {
  use id <- decode.field("id", decode.int)
  use born <- decode.field("born", decode.optional(decode.int))
  use died <- decode.field("died", decode.optional(decode.int))
  use form <- texts(["sort_name", "display_name", "nationality", "bio"])
  let number = fn(n: Option(Int)) {
    case n {
      Some(v) -> int.to_string(v)
      None -> ""
    }
  }
  let form =
    form
    |> dict.insert("born", number(born))
    |> dict.insert("died", number(died))
  decode.success(Record(id:, form:, subjects: [], images: []))
}

pub fn artwork_decoder() -> Decoder(Record) {
  use id <- decode.field("id", decode.int)
  use artist <- decode.field("artist_id", decode.int)
  use framed <- decode.field("framed", decode.bool)
  use subjects <- decode.field("subjects", decode.list(decode.string))
  use images <- decode.field("images", decode.list(image_decoder()))
  use form <- texts(artwork_fields)
  let form =
    form
    |> dict.insert("artist_id", int.to_string(artist))
    |> dict.insert("framed", case framed {
      True -> "on"
      False -> ""
    })
  decode.success(Record(id:, form:, subjects:, images:))
}

/// One table row: an id for actions and the cells to show.
pub type Row {
  Row(id: Int, cells: List(String), done: Bool)
}

fn text(name: String, then: fn(String) -> Decoder(a)) -> Decoder(a) {
  decode.field(name, decode.string, then)
}

pub fn artwork_row() -> Decoder(Row) {
  use id <- decode.field("id", decode.int)
  use title <- text("title")
  use artist <- text("artist")
  use status <- text("status")
  decode.success(Row(id, [title, artist, status], False))
}

pub fn inquiry_row() -> Decoder(Row) {
  use id <- decode.field("id", decode.int)
  use created <- text("created_at")
  use name <- text("name")
  use email <- text("email")
  use kind <- text("kind")
  use artwork <- text("artwork")
  use message <- text("message")
  use handled <- decode.field("handled", decode.bool)
  let about = case artwork {
    "" -> kind
    _ -> kind <> ": " <> artwork
  }
  decode.success(Row(
    id,
    [string.slice(created, 0, 10), name, email, about, message],
    handled,
  ))
}

pub fn user_row() -> Decoder(Row) {
  use name <- text("name")
  use email <- text("email")
  use role <- text("role")
  use joined <- text("joined")
  use seen <- text("last_seen")
  use favorites <- decode.field("favorites", decode.int)
  use viewed <- decode.field("viewed", decode.int)
  use inquiries <- decode.field("inquiries", decode.int)
  decode.success(Row(
    0,
    [
      name,
      email,
      role,
      joined,
      seen,
      int.to_string(favorites),
      int.to_string(viewed),
      int.to_string(inquiries),
    ],
    False,
  ))
}

/// One analytics table.
pub type Section {
  Section(title: String, heading: String, rows: List(Row))
}

fn stat_rows() -> Decoder(List(Row)) {
  decode.list({
    use label <- text("label")
    use views <- decode.field("views", decode.int)
    use visitors <- decode.field("visitors", decode.int)
    decode.success(Row(
      0,
      [label, int.to_string(views), int.to_string(visitors)],
      False,
    ))
  })
}

/// The report, plus the number of crawler visits.
pub fn report_decoder() -> Decoder(#(List(Section), Int)) {
  let section = fn(name, title, heading, then) {
    use rows <- decode.field(name, stat_rows())
    then(Section(title, heading, rows))
  }
  use pages <- section("pages", "Top pages", "Page")
  use days <- section("days", "Visits by day", "Day")
  use works <- section("works", "Top works", "Work")
  use artists <- section("artists", "Top artists", "Artist")
  use referrers <- section("referrers", "Referrers", "Site")
  use misses <- section("misses", "Searches with no results", "Search")
  use countries <- section("countries", "Countries", "Country")
  use devices <- section("devices", "Devices", "Device")
  use bots <- decode.field("bot_views", decode.int)
  decode.success(#(
    [pages, days, works, artists, referrers, misses, countries, devices],
    bots,
  ))
}
