//// Price labels shown by islands. Must match Go `catalog.PriceLabel`
//// exactly; test/price_test.gleam mirrors server/internal/catalog tests.

import gleam/int
import gleam/list
import gleam/option.{type Option, None, Some}
import gleam/string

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
  case status, signed_in, price_cents {
    Sold, _, _ -> "Sold"
    _, False, _ -> "Sign in for price"
    _, True, None -> "Price on request"
    _, True, Some(cents) -> format_usd(cents)
  }
}

/// 350000 -> "$3,500"; 12345678 -> "$123,456.78"
pub fn format_usd(cents: Int) -> String {
  let sign = case cents < 0 {
    True -> "-"
    False -> ""
  }
  let cents = int.absolute_value(cents)
  let dollars =
    int.to_string(cents / 100)
    |> string.to_graphemes
    |> list.reverse
    |> list.sized_chunk(3)
    |> list.map(fn(chunk) { string.concat(list.reverse(chunk)) })
    |> list.reverse
    |> string.join(",")
  let rest = case cents % 100 {
    0 -> ""
    r -> "." <> string.pad_start(int.to_string(r), 2, "0")
  }
  sign <> "$" <> dollars <> rest
}
