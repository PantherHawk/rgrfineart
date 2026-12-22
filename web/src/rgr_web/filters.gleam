//// Listing/search filter state, encoded in the URL exactly like Go's
//// `catalog.Filter.Encode` (sorted keys, sorted values, defaults omitted) so
//// server and client always agree on the canonical URL.

import gleam/bit_array
import gleam/int
import gleam/list
import gleam/result
import gleam/string
import gleam/uri

pub type Facet {
  Artist
  Subject
  Category
  Decade
  Price
  Availability
}

pub type Filter {
  Filter(
    query: String,
    artists: List(String),
    subjects: List(String),
    categories: List(String),
    decades: List(String),
    prices: List(String),
    statuses: List(String),
    sort: String,
    page: Int,
  )
}

/// Default filter: no query, sort "recent" (or "relevance" once a query is set), page 1.
pub fn empty() -> Filter {
  Filter("", [], [], [], [], [], [], "recent", 1)
}

pub fn facet_key(facet: Facet) -> String {
  case facet {
    Artist -> "artist"
    Subject -> "subject"
    Category -> "category"
    Decade -> "decade"
    Price -> "price"
    Availability -> "status"
  }
}

/// Add the value if absent, remove it if present. Always resets page to 1.
pub fn toggle(filter: Filter, facet: Facet, value: String) -> Filter {
  let flip = fn(values: List(String)) {
    case list.contains(values, value) {
      True -> list.filter(values, fn(v) { v != value })
      False -> list.sort([value, ..values], string.compare)
    }
  }
  let f = Filter(..filter, page: 1)
  case facet {
    Artist -> Filter(..f, artists: flip(f.artists))
    Subject -> Filter(..f, subjects: flip(f.subjects))
    Category -> Filter(..f, categories: flip(f.categories))
    Decade -> Filter(..f, decades: flip(f.decades))
    Price -> Filter(..f, prices: flip(f.prices))
    Availability -> Filter(..f, statuses: flip(f.statuses))
  }
}

/// The values selected for one facet.
pub fn selected(filter: Filter, facet: Facet) -> List(String) {
  case facet {
    Artist -> filter.artists
    Subject -> filter.subjects
    Category -> filter.categories
    Decade -> filter.decades
    Price -> filter.prices
    Availability -> filter.statuses
  }
}

fn default_sort(query: String) -> String {
  case query {
    "" -> "recent"
    _ -> "relevance"
  }
}

/// Set the text query; resets page and switches default sort to relevance.
pub fn with_query(filter: Filter, query: String) -> Filter {
  let query = string.trim(query)
  let was_default = filter.sort == default_sort(filter.query)
  let sort = case was_default || { query == "" && filter.sort == "relevance" } {
    True -> default_sort(query)
    False -> filter.sort
  }
  Filter(..filter, query: query, sort: sort, page: 1)
}

/// Canonical query string without the leading "?".
pub fn to_query(filter: Filter) -> String {
  let sort = case filter.sort == default_sort(filter.query) {
    True -> []
    False -> [filter.sort]
  }
  let query = case filter.query {
    "" -> []
    q -> [q]
  }
  let page = case filter.page > 1 {
    True -> [int.to_string(filter.page)]
    False -> []
  }
  // Keys are listed in sorted order, as Go's url.Values.Encode does.
  [
    #("artist", filter.artists),
    #("category", filter.categories),
    #("decade", filter.decades),
    #("page", page),
    #("price", filter.prices),
    #("q", query),
    #("sort", sort),
    #("status", filter.statuses),
    #("subject", filter.subjects),
  ]
  |> list.flat_map(fn(entry) {
    list.map(entry.1, fn(v) { entry.0 <> "=" <> escape(v) })
  })
  |> string.join("&")
}

/// Go's url.QueryEscape: unreserved bytes as-is, space as "+", rest as %XX.
fn escape(value: String) -> String {
  escape_bytes(bit_array.from_string(value), "")
}

fn escape_bytes(bytes: BitArray, out: String) -> String {
  case bytes {
    <<byte, rest:bytes>> -> escape_bytes(rest, out <> escape_byte(byte))
    _ -> out
  }
}

fn escape_byte(b: Int) -> String {
  let unreserved =
    { b >= 0x30 && b <= 0x39 }
    || { b >= 0x41 && b <= 0x5A }
    || { b >= 0x61 && b <= 0x7A }
    || b == 0x2D
    || b == 0x2E
    || b == 0x5F
    || b == 0x7E
  case b {
    0x20 -> "+"
    _ ->
      case unreserved {
        True -> bit_array.to_string(<<b>>) |> result.unwrap("")
        False -> "%" <> string.pad_start(int.to_base16(b), 2, "0")
      }
  }
}

/// Parse a query string (with or without "?"), ignoring unknown keys.
pub fn from_query(query: String) -> Filter {
  let query = case query {
    "?" <> rest -> rest
    _ -> query
  }
  let pairs =
    string.split(query, "&")
    |> list.filter_map(fn(part) {
      case string.split_once(part, "=") {
        Ok(#(k, v)) -> Ok(#(k, unescape(v)))
        Error(_) -> Error(Nil)
      }
    })
  let all = fn(key) {
    pairs
    |> list.filter_map(fn(p) {
      case p.0 == key && p.1 != "" {
        True -> Ok(p.1)
        False -> Error(Nil)
      }
    })
    |> list.unique
    |> list.sort(string.compare)
  }
  let first = fn(key) { list.key_find(pairs, key) |> result.unwrap("") }
  let q = string.trim(first("q"))
  let sort = case first("sort") {
    "" -> default_sort(q)
    s -> s
  }
  let page = case int.parse(first("page")) {
    Ok(n) if n > 0 -> n
    _ -> 1
  }
  Filter(
    q,
    all("artist"),
    all("subject"),
    all("category"),
    all("decade"),
    all("price"),
    all("status"),
    sort,
    page,
  )
}

fn unescape(value: String) -> String {
  let spaced = string.replace(value, "+", " ")
  uri.percent_decode(spaced) |> result.unwrap(spaced)
}

/// Number of active facet selections (for the "Filters (3)" button).
pub fn active_count(filter: Filter) -> Int {
  [Artist, Subject, Category, Decade, Price, Availability]
  |> list.fold(0, fn(n, facet) { n + list.length(selected(filter, facet)) })
}
