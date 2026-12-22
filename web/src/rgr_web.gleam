//// Entry point for the browser bundle (see `make islands`).

import rgr_web/islands/search

pub fn main() -> Nil {
  search.boot()
  register_service_worker()
}

@external(javascript, "./rgr_web_ffi.mjs", "registerServiceWorker")
fn register_service_worker() -> Nil
