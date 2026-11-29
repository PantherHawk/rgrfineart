//// Listing/search filter state, encoded in the URL exactly like Go's
//// `catalog.Filter.Encode` (sorted keys, sorted values, defaults omitted) so
//// server and client always agree on the canonical URL.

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
  let _ = #(filter, facet, value)
  todo as "M5: toggle"
}

/// Set the text query; resets page and switches default sort to relevance.
pub fn with_query(filter: Filter, query: String) -> Filter {
  let _ = #(filter, query)
  todo as "M5: with_query"
}

/// Canonical query string without the leading "?".
pub fn to_query(filter: Filter) -> String {
  let _ = filter
  todo as "M5: to_query"
}

/// Parse a query string (with or without "?"), ignoring unknown keys.
pub fn from_query(query: String) -> Filter {
  let _ = query
  todo as "M5: from_query"
}

/// Number of active facet selections (for the "Filters (3)" button).
pub fn active_count(filter: Filter) -> Int {
  let _ = filter
  todo as "M5: active_count"
}
