//// Price labels shown by islands. Must match Go `catalog.PriceLabel`
//// exactly; test/price_test.gleam mirrors server/internal/catalog tests.

import gleam/option.{type Option}

pub type Status {
  Draft
  Preview
  Available
  OnHold
  Sold
}

pub fn status_from_string(s: String) -> Result(Status, Nil) {
  case s {
    "draft" -> Ok(Draft)
    "preview" -> Ok(Preview)
    "available" -> Ok(Available)
    "on_hold" -> Ok(OnHold)
    "sold" -> Ok(Sold)
    _ -> Error(Nil)
  }
}

/// "Sign in for price" | "$3,500" | "Price on request" | "Sold"
pub fn label(
  status: Status,
  price_cents: Option(Int),
  signed_in: Bool,
) -> String {
  let _ = #(status, price_cents, signed_in)
  todo as "M5: price label"
}

/// 350000 -> "$3,500"; 12345678 -> "$123,456.78"
pub fn format_usd(cents: Int) -> String {
  let _ = cents
  todo as "M5: format_usd"
}
