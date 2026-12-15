//// Search/listing island. Mounted on `<div data-island="search">` with its
//// initial state embedded as JSON by the Go server, so it hydrates without a
//// request. Without JS the server-rendered form still works.

import gleam/option.{type Option}
import lustre/effect.{type Effect}
import lustre/element.{type Element}
import rgr_web/filters.{type Facet, type Filter}
import rgr_web/price

pub type Card {
  Card(
    slug: String,
    title: String,
    artist: String,
    date_text: String,
    medium: String,
    status: price.Status,
    price_cents: Option(Int),
    thumb: String,
    width: Int,
    height: Int,
  )
}

pub type FacetValue {
  FacetValue(value: String, label: String, count: Int)
}

pub type Model {
  Model(
    filter: Filter,
    cards: List(Card),
    total: Int,
    facets: List(#(Facet, List(FacetValue))),
    signed_in: Bool,
    loading: Bool,
  )
}

pub type Msg {
  UserToggledFacet(Facet, String)
  UserTypedQuery(String)
  UserClearedFilters
  ApiReturnedResults(
    Result(#(List(Card), Int, List(#(Facet, List(FacetValue)))), String),
  )
}

/// Decode the embedded JSON state.
pub fn init(flags: String) -> #(Model, Effect(Msg)) {
  let _ = flags
  todo as "M5: init"
}

pub fn update(model: Model, msg: Msg) -> #(Model, Effect(Msg)) {
  let _ = #(model, msg)
  todo as "M5: update"
}

/// Results heading ("7 works" / "1 work" / "No works match"), facet
/// fieldsets with checkboxes (checked when selected, count in label),
/// and a grid of cards linking to /artworks/{slug}, each img with
/// width/height/alt/loading="lazy".
pub fn view(model: Model) -> Element(Msg) {
  let _ = model
  todo as "M5: view"
}
