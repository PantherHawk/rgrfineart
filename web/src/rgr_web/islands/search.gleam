//// Search/listing island. Mounted on `<div data-island="search">` with its
//// initial state embedded as JSON by the Go server, so it hydrates without a
//// request. Without JS the server-rendered form still works.

import gleam/dict
import gleam/dynamic/decode.{type Decoder}
import gleam/int
import gleam/json
import gleam/list
import gleam/option.{type Option}
import gleam/result
import lustre
import lustre/attribute as a
import lustre/effect.{type Effect}
import lustre/element.{type Element}
import lustre/element/html
import lustre/event
import rgr_web/filters.{
  type Facet, type Filter, Artist, Availability, Category, Decade, Filter, Price,
  Subject,
}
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
  UserChangedSort(String)
  ApiReturnedResults(
    Result(#(List(Card), Int, List(#(Facet, List(FacetValue)))), String),
  )
}

type Results =
  #(List(Card), Int, List(#(Facet, List(FacetValue))))

/// Facets in the order the server renders them.
const facets_in_order = [
  #(Artist, "Artist"),
  #(Subject, "Subject"),
  #(Category, "Category"),
  #(Decade, "Decade"),
  #(Availability, "Availability"),
  #(Price, "Price"),
]

fn card_decoder() -> Decoder(Card) {
  use slug <- decode.field("slug", decode.string)
  use title <- decode.field("title", decode.string)
  use artist <- decode.field("artist", decode.string)
  use date_text <- decode.field("date_text", decode.string)
  use medium <- decode.field("medium", decode.string)
  use status <- decode.field("status", status_decoder())
  use price_cents <- decode.field("price_cents", decode.optional(decode.int))
  use thumb <- decode.field("thumb", decode.string)
  use width <- decode.field("width", decode.int)
  use height <- decode.field("height", decode.int)
  decode.success(Card(
    slug:,
    title:,
    artist:,
    date_text:,
    medium:,
    status:,
    price_cents:,
    thumb:,
    width:,
    height:,
  ))
}

fn status_decoder() -> Decoder(price.Status) {
  use s <- decode.then(decode.string)
  case price.status_from_string(s) {
    Ok(status) -> decode.success(status)
    Error(_) -> decode.failure(price.Draft, "Status")
  }
}

fn value_decoder() -> Decoder(FacetValue) {
  use value <- decode.field("value", decode.string)
  use label <- decode.field("label", decode.string)
  use count <- decode.field("count", decode.int)
  decode.success(FacetValue(value:, label:, count:))
}

fn facets_decoder() -> Decoder(List(#(Facet, List(FacetValue)))) {
  use by_key <- decode.then(decode.dict(
    decode.string,
    decode.list(value_decoder()),
  ))
  facets_in_order
  |> list.filter_map(fn(entry) {
    dict.get(by_key, filters.facet_key(entry.0))
    |> result.map(fn(values) { #(entry.0, values) })
  })
  |> decode.success
}

fn results_decoder() -> Decoder(Results) {
  use cards <- decode.field("cards", decode.list(card_decoder()))
  use total <- decode.field("total", decode.int)
  use facets <- decode.field("facets", facets_decoder())
  decode.success(#(cards, total, facets))
}

/// Decode the embedded JSON state.
pub fn init(flags: String) -> #(Model, Effect(Msg)) {
  let decoder = {
    use signed_in <- decode.field("signed_in", decode.bool)
    use query <- decode.field("query", decode.string)
    use results <- decode.then(results_decoder())
    decode.success(Model(
      filter: filters.from_query(query),
      cards: results.0,
      total: results.1,
      facets: results.2,
      signed_in: signed_in,
      loading: False,
    ))
  }
  let model =
    json.parse(flags, decoder)
    |> result.unwrap(Model(filters.empty(), [], 0, [], False, False))
  #(model, effect.none())
}

pub fn update(model: Model, msg: Msg) -> #(Model, Effect(Msg)) {
  case msg {
    UserToggledFacet(facet, value) ->
      search(model, filters.toggle(model.filter, facet, value))
    UserTypedQuery(query) ->
      search(model, filters.with_query(model.filter, query))
    UserClearedFilters -> {
      let #(model, effect) = search(model, filters.empty())
      #(model, effect.batch([effect, clear_input()]))
    }
    UserChangedSort(sort) ->
      search(model, Filter(..model.filter, sort: sort, page: 1))
    ApiReturnedResults(Ok(#(cards, total, facets))) -> #(
      Model(..model, cards:, total:, facets:, loading: False),
      effect.none(),
    )
    // The server-rendered page is the fallback: load it for the same filters.
    ApiReturnedResults(Error(_)) -> #(
      Model(..model, loading: False),
      effect.from(fn(_) { reload() }),
    )
  }
}

fn search(model: Model, filter: Filter) -> #(Model, Effect(Msg)) {
  let query = filters.to_query(filter)
  let load =
    effect.from(fn(dispatch) {
      fetch_results(query, fn(body) {
        let results = case body {
          Ok(text) ->
            json.parse(text, results_decoder())
            |> result.replace_error("bad response")
          Error(reason) -> Error(reason)
        }
        dispatch(ApiReturnedResults(results))
      })
    })
  #(Model(..model, filter:, loading: True), load)
}

fn clear_input() -> Effect(Msg) {
  effect.from(fn(_) { set_input("") })
}

/// Debounced GET /api/search; also keeps the address bar shareable.
@external(javascript, "./search_ffi.mjs", "fetchResults")
fn fetch_results(query: String, done: fn(Result(String, String)) -> Nil) -> Nil

@external(javascript, "./search_ffi.mjs", "reload")
fn reload() -> Nil

@external(javascript, "./search_ffi.mjs", "setInput")
fn set_input(value: String) -> Nil

@external(javascript, "./search_ffi.mjs", "takeState")
fn take_state() -> Result(String, Nil)

@external(javascript, "./search_ffi.mjs", "watchInput")
fn watch_input(typed: fn(String) -> Nil) -> Nil

/// Mount the island if this page has one.
pub fn boot() -> Nil {
  case take_state() {
    Error(_) -> Nil
    Ok(flags) -> {
      let app = lustre.application(init, update, view)
      case lustre.start(app, "[data-island=search]", flags) {
        Ok(runtime) ->
          watch_input(fn(text) {
            lustre.send(runtime, lustre.dispatch(UserTypedQuery(text)))
          })
        Error(_) -> reload()
      }
    }
  }
}

/// Results heading ("7 works" / "1 work" / "No works match"), facet
/// fieldsets with checkboxes (checked when selected, count in label),
/// and a grid of cards linking to /artworks/{slug}, each img with
/// width/height/alt/loading="lazy".
pub fn view(model: Model) -> Element(Msg) {
  element.fragment([view_results(model), view_filters(model)])
}

fn view_results(model: Model) -> Element(Msg) {
  let count = case model.total {
    0 -> "No works match"
    1 -> "1 work"
    n -> int.to_string(n) <> " works"
  }
  let active = model.filter != filters.empty()
  html.div([a.attribute("aria-busy", bool_string(model.loading))], [
    html.div([a.class("toolbar")], [
      html.p(
        [
          a.attribute("data-testid", "result-count"),
          a.role("status"),
          a.class("count-line"),
        ],
        [html.text(count)],
      ),
      case active {
        True ->
          html.button(
            [
              a.type_("button"),
              a.class("ghost"),
              event.on_click(UserClearedFilters),
            ],
            [html.text("Clear filters")],
          )
        False -> element.none()
      },
    ]),
    html.ul(
      [a.class("works")],
      list.map(model.cards, view_card(_, model.signed_in)),
    ),
    view_pager(model),
  ])
}

fn bool_string(b: Bool) -> String {
  case b {
    True -> "true"
    False -> "false"
  }
}

fn view_card(card: Card, signed_in: Bool) -> Element(Msg) {
  let teaser = card.status == price.Preview && !signed_in
  let detail = case card.medium, card.date_text {
    "", d -> d
    m, "" -> m
    m, d -> m <> " · " <> d
  }
  let alt = case teaser {
    True -> "Image coming soon"
    False -> card.title <> " by " <> card.artist
  }
  let line = fn(class, text) {
    case text {
      "" -> element.none()
      _ -> html.span([a.class(class)], [html.text(text)])
    }
  }
  html.li([a.classes([#("work", True), #("teaser", teaser)])], [
    html.a([a.href("/artworks/" <> card.slug)], [
      html.div([a.class("thumb")], [
        html.img([
          a.src(card.thumb),
          a.width(card.width),
          a.height(card.height),
          a.alt(alt),
          a.attribute("loading", "lazy"),
          a.attribute("decoding", "async"),
        ]),
      ]),
      html.div([a.class("cap")], [
        html.span([a.class("t")], [html.text(card.title)]),
        line("muted line", card.artist),
        line("muted line", detail),
        case teaser {
          True -> line("muted line", "Sign in to see this work")
          False ->
            line("line", price.label(card.status, card.price_cents, signed_in))
        },
        case card.status {
          price.OnHold -> line("badge hold", "On hold")
          _ -> element.none()
        },
      ]),
    ]),
  ])
}

/// Matches catalog.DefaultPerPage on the server.
const per_page = 48

fn view_pager(model: Model) -> Element(Msg) {
  let pages = int.max({ model.total + per_page - 1 } / per_page, 1)
  let page = model.filter.page
  let link = fn(n, text, rel) {
    let query = filters.to_query(Filter(..model.filter, page: n))
    html.a(
      [a.class("btn ghost"), a.href("?" <> query), a.attribute("rel", rel)],
      [html.text(text)],
    )
  }
  case pages > 1 {
    False -> element.none()
    True ->
      html.nav([a.class("pager"), a.attribute("aria-label", "Pages")], [
        case page > 1 {
          True -> link(page - 1, "Previous", "prev")
          False -> element.none()
        },
        html.span([a.class("muted page-of")], [
          html.text(
            "Page " <> int.to_string(page) <> " of " <> int.to_string(pages),
          ),
        ]),
        case page < pages {
          True -> link(page + 1, "Next", "next")
          False -> element.none()
        },
      ])
  }
}

fn view_filters(model: Model) -> Element(Msg) {
  html.aside([a.class("filters"), a.attribute("aria-label", "Filters")], [
    html.div([], [
      view_sort(model),
      ..list.map(model.facets, view_facet(model.filter, _))
    ]),
  ])
}

fn view_sort(model: Model) -> Element(Msg) {
  let base = [
    #("recent", "Newest"),
    #("artist", "Artist A–Z"),
    #("year", "Year, oldest first"),
  ]
  let priced = case model.signed_in {
    True -> [
      #("price", "Price, low to high"),
      #("-price", "Price, high to low"),
    ]
    False -> []
  }
  let relevance = case model.filter.query {
    "" -> []
    _ -> [#("relevance", "Most relevant")]
  }
  html.div([a.class("field")], [
    html.label([a.for("sort")], [html.text("Sort by")]),
    html.select(
      [a.id("sort"), event.on_change(UserChangedSort)],
      list.map(list.flatten([relevance, base, priced]), fn(option) {
        html.option(
          [a.value(option.0), a.selected(option.0 == model.filter.sort)],
          option.1,
        )
      }),
    ),
  ])
}

fn view_facet(
  filter: Filter,
  group: #(Facet, List(FacetValue)),
) -> Element(Msg) {
  let #(facet, values) = group
  let title =
    list.key_find(facets_in_order, facet)
    |> result.unwrap("")
  let selected = filters.selected(filter, facet)
  let open = selected != [] || facet == Artist || facet == Category
  html.details([a.open(open), a.attribute("aria-label", title)], [
    html.summary([], [html.text(title)]),
    html.ul(
      [],
      list.map(values, fn(v) {
        html.li([], [
          html.label([], [
            html.input([
              a.type_("checkbox"),
              a.name(filters.facet_key(facet)),
              a.value(v.value),
              a.checked(list.contains(selected, v.value)),
              event.on_check(fn(_) { UserToggledFacet(facet, v.value) }),
            ]),
            html.span([], [
              html.text(v.label <> " (" <> int.to_string(v.count) <> ")"),
            ]),
          ]),
        ])
      }),
    ),
  ])
}
