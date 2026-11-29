//// Mirrors server/internal/catalog TestPriceLabel / TestFormatUSD.

import gleam/option.{None, Some}
import rgr_web/price.{Available, OnHold, Preview, Sold}

pub fn guest_is_gated_test() {
  assert price.label(Available, Some(350_000), False) == "Sign in for price"
  assert price.label(Available, None, False) == "Sign in for price"
}

pub fn signed_in_sees_price_test() {
  assert price.label(Available, Some(350_000), True) == "$3,500"
  assert price.label(OnHold, Some(445_000), True) == "$4,450"
  assert price.label(Preview, Some(100_000), True) == "$1,000"
}

pub fn price_on_request_test() {
  assert price.label(Available, None, True) == "Price on request"
}

pub fn sold_hides_price_test() {
  assert price.label(Sold, Some(80_000), True) == "Sold"
  assert price.label(Sold, Some(80_000), False) == "Sold"
}

pub fn format_usd_test() {
  assert price.format_usd(0) == "$0"
  assert price.format_usd(80_000) == "$800"
  assert price.format_usd(100_000) == "$1,000"
  assert price.format_usd(12_345_678) == "$123,456.78"
  assert price.format_usd(100_000_000) == "$1,000,000"
}

pub fn status_parse_test() {
  assert price.status_from_string("on_hold") == Ok(OnHold)
  assert price.status_from_string("bogus") == Error(Nil)
}
