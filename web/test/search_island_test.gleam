import gleam/option.{None, Some}
import gleam/string
import lustre/element
import rgr_web/filters.{Artist}
import rgr_web/islands/search.{
  Card, FacetValue, Model, UserClearedFilters, UserToggledFacet,
}
import rgr_web/price.{Available, Sold}

fn model(signed_in: Bool) -> search.Model {
  Model(
    filter: filters.empty(),
    cards: [
      Card(
        "country-dressmaking",
        "Country Dressmaking",
        "Peggy Bacon",
        "ca. 1925",
        "Drypoint",
        Available,
        Some(180_000),
        "/img/cd-640.jpg",
        640,
        880,
      ),
      Card(
        "outskirts-of-town-from-wellfleet-series",
        "Outskirts of Town",
        "Peggy Bacon",
        "1941",
        "Drypoint",
        Sold,
        Some(80_000),
        "/img/o-640.jpg",
        640,
        650,
      ),
    ],
    total: 2,
    facets: [
      #(Artist, [
        FacetValue("bacon-peggy", "Bacon, Peggy", 6),
        FacetValue("barnet-will", "Barnet, Will", 1),
      ]),
    ],
    signed_in: signed_in,
    loading: False,
  )
}

fn html(m: search.Model) -> String {
  search.view(m) |> element.to_string
}

pub fn renders_count_and_cards_test() {
  let out = html(model(False))
  assert string.contains(out, "2 works")
  assert string.contains(out, "href=\"/artworks/country-dressmaking\"")
  assert string.contains(out, "Country Dressmaking")
}

pub fn singular_and_empty_counts_test() {
  let one = Model(..model(False), total: 1)
  assert string.contains(html(one), "1 work")
  let none = Model(..model(False), total: 0, cards: [])
  assert string.contains(html(none), "No works match")
}

pub fn guest_never_sees_prices_test() {
  let out = html(model(False))
  assert string.contains(out, "Sign in for price")
  assert !string.contains(out, "$1,800")
}

pub fn collector_sees_prices_test() {
  let out = html(model(True))
  assert string.contains(out, "$1,800")
  assert string.contains(out, "Sold")
  assert !string.contains(out, "$800")
}

pub fn images_are_lazy_with_dimensions_test() {
  let out = html(model(False))
  assert string.contains(out, "loading=\"lazy\"")
  assert string.contains(out, "width=\"640\"")
  assert string.contains(out, "height=\"880\"")
  assert string.contains(out, "alt=\"Country Dressmaking by Peggy Bacon\"")
}

pub fn facets_render_with_counts_test() {
  let out = html(model(False))
  assert string.contains(out, "Bacon, Peggy (6)")
  assert string.contains(out, "Barnet, Will (1)")
}

pub fn toggling_facet_updates_filter_and_loads_test() {
  let #(m, _effect) =
    search.update(model(False), UserToggledFacet(Artist, "barnet-will"))
  assert m.filter.artists == ["barnet-will"]
  assert m.loading
  assert string.contains(html(m), "checked")
}

pub fn clear_filters_test() {
  let #(m, _) =
    search.update(model(False), UserToggledFacet(Artist, "barnet-will"))
  let #(m, _) = search.update(m, UserClearedFilters)
  assert m.filter == filters.empty()
}

pub fn init_decodes_embedded_state_test() {
  let flags =
    "{\"signed_in\":false,\"total\":1,\"query\":\"artist=barnet-will\",\"cards\":[{\"slug\":\"makeshift-kitchen\",\"title\":\"Makeshift Kitchen\",\"artist\":\"Will Barnet\",\"date_text\":\"ca. 1935\",\"medium\":\"Aquatint\",\"status\":\"available\",\"price_cents\":null,\"thumb\":\"/img/mk.jpg\",\"width\":640,\"height\":576}],\"facets\":{}}"
  let #(m, _) = search.init(flags)
  assert m.total == 1
  assert m.filter.artists == ["barnet-will"]
  let assert [card] = m.cards
  assert card.price_cents == None
}
