//// The admin app (`/admin`). Each section is its own address, so the links in
//// the server-rendered navigation are ordinary page loads.

import gleam/dict
import gleam/dynamic/decode.{type Decoder}
import gleam/int
import gleam/json
import gleam/list
import gleam/option.{type Option, None, Some}
import gleam/string
import lustre
import lustre/attribute as a
import lustre/effect.{type Effect}
import lustre/element.{type Element}
import lustre/element/html
import lustre/event
import rgr_web/admin/data.{
  type Form, type Image, type Record, type Route, type Row, type Section,
  Analytics, Artists, Artworks, Dashboard, Image, Inquiries, NewArtwork, People,
  Record,
}

pub type Notice {
  Saved(String)
  Failed(String)
}

pub type Model {
  Model(
    route: Route,
    csrf: String,
    rows: List(Row),
    artists: List(Record),
    summary: List(#(String, Int)),
    report: List(Section),
    bots: Int,
    editing: Option(Record),
    typing: String,
    notice: Option(Notice),
    busy: Bool,
  )
}

pub type Msg {
  GotRows(List(Row))
  GotArtists(List(Record))
  GotSummary(List(#(String, Int)))
  GotRecord(Record)
  GotReport(#(List(Section), Int))
  SavedRecord(Record)
  Uploaded(Image)
  Changed
  ApiFailed(String)
  UserClickedNew
  UserClickedEdit(Int)
  UserTyped(String, String)
  UserTypedSubject(String)
  UserAddedSubject
  UserRemovedSubject(String)
  UserChoseFile
  UserTypedAlt(String, String)
  UserRemovedImage(String)
  UserSubmitted
  UserMarkedHandled(Int)
  UserDeletedInquiry(Int)
}

pub fn boot() -> Nil {
  case take_root() {
    Ok(csrf) -> {
      let app = lustre.application(init, update, view)
      let assert Ok(_) = lustre.start(app, "#admin-app", csrf)
      Nil
    }
    Error(_) -> Nil
  }
}

fn init(csrf: String) -> #(Model, Effect(Msg)) {
  let route = data.route(path())
  let model =
    Model(
      route:,
      csrf:,
      rows: [],
      artists: [],
      summary: [],
      report: [],
      bots: 0,
      editing: None,
      typing: "",
      notice: None,
      busy: False,
    )
  let model = case route {
    NewArtwork -> Model(..model, editing: Some(blank()))
    _ -> model
  }
  #(model, load(model))
}

fn blank() -> Record {
  Record(id: 0, form: dict.new(), subjects: [], images: [])
}

// --- talking to the API -----------------------------------------------------

fn call(
  model: Model,
  method: String,
  url: String,
  body: String,
  decoder: Decoder(a),
  to_msg: fn(a) -> Msg,
) -> Effect(Msg) {
  use dispatch <- effect.from
  use status, text <- request(method, url, body, model.csrf)
  dispatch(reply(status, text, decoder, to_msg))
}

fn reply(
  status: Int,
  text: String,
  decoder: Decoder(a),
  to_msg: fn(a) -> Msg,
) -> Msg {
  case status {
    204 -> Changed
    200 | 201 ->
      case json.parse(text, decoder) {
        Ok(value) -> to_msg(value)
        Error(_) ->
          ApiFailed("The server sent an answer this page cannot read.")
      }
    401 -> ApiFailed("You have been signed out. Sign in again to continue.")
    _ -> {
      let message = {
        use error <- decode.field("error", decode.string)
        decode.success(error)
      }
      case json.parse(text, message) {
        Ok(error) -> ApiFailed(error)
        Error(_) -> ApiFailed("That did not work. Please try again.")
      }
    }
  }
}

fn items(decoder: Decoder(a)) -> Decoder(List(a)) {
  use list <- decode.field("items", decode.list(decoder))
  decode.success(list)
}

fn rows(model: Model, url: String, decoder: Decoder(Row)) -> Effect(Msg) {
  call(model, "GET", url, "", items(decoder), GotRows)
}

fn load(model: Model) -> Effect(Msg) {
  let artists =
    call(
      model,
      "GET",
      "/api/admin/artists",
      "",
      items(data.artist_decoder()),
      GotArtists,
    )
  case model.route {
    Dashboard -> {
      let count = fn(name, label, then) {
        use n <- decode.field(name, decode.int)
        then(#(label, n))
      }
      let summary = {
        use a <- count("artworks", "Artworks")
        use b <- count("drafts", "Drafts")
        use c <- count("open_inquiries", "Open inquiries")
        use d <- count("people", "People")
        decode.success([a, b, c, d])
      }
      call(model, "GET", "/api/admin/dashboard", "", summary, GotSummary)
    }
    Artworks ->
      effect.batch([
        artists,
        rows(model, "/api/admin/artworks", data.artwork_row()),
      ])
    NewArtwork -> artists
    Artists -> artists
    Inquiries -> rows(model, "/api/admin/inquiries", data.inquiry_row())
    People -> rows(model, "/api/admin/users", data.user_row())
    Analytics ->
      call(
        model,
        "GET",
        "/api/admin/analytics",
        "",
        data.report_decoder(),
        GotReport,
      )
  }
}

// --- update -----------------------------------------------------------------

fn edit(model: Model, change: fn(Record) -> Record) -> Model {
  Model(..model, editing: option.map(model.editing, change), notice: None)
}

fn save(model: Model) -> #(Model, Effect(Msg)) {
  case model.editing {
    None -> #(model, effect.none())
    Some(record) -> {
      let #(base, body, decoder) = case model.route {
        Artists -> #(
          "/api/admin/artists",
          data.artist_body(record.form),
          data.artist_decoder(),
        )
        _ -> #(
          "/api/admin/artworks",
          Ok(data.artwork_body(
            record.form,
            record.subjects,
            model.typing,
            record.images,
          )),
          data.artwork_decoder(),
        )
      }
      case body {
        Error(message) -> #(
          Model(..model, notice: Some(Failed(message))),
          effect.none(),
        )
        Ok(body) -> {
          let #(method, url) = case record.id {
            0 -> #("POST", base)
            id -> #("PUT", base <> "/" <> int.to_string(id))
          }
          #(
            Model(..model, busy: True, notice: None),
            call(model, method, url, json.to_string(body), decoder, SavedRecord),
          )
        }
      }
    }
  }
}

fn update(model: Model, msg: Msg) -> #(Model, Effect(Msg)) {
  let none = effect.none()
  case msg {
    GotRows(rows) -> #(Model(..model, rows:), none)
    GotArtists(artists) -> #(Model(..model, artists:), none)
    GotSummary(summary) -> #(Model(..model, summary:), none)
    GotReport(#(report, bots)) -> #(Model(..model, report:, bots:), none)
    GotRecord(record) -> #(
      Model(..model, editing: Some(record), typing: "", notice: None),
      none,
    )
    SavedRecord(record) -> {
      let model =
        Model(
          ..model,
          editing: Some(record),
          typing: "",
          busy: False,
          notice: Some(Saved("Saved")),
        )
      #(model, load(model))
    }
    Uploaded(image) -> #(
      Model(
        ..edit(model, fn(r) {
          Record(
            ..r,
            images: list.append(
              list.filter(r.images, fn(i) { i.key != image.key }),
              [image],
            ),
          )
        }),
        busy: False,
      ),
      none,
    )
    Changed -> #(model, load(model))
    ApiFailed(message) -> #(
      Model(..model, busy: False, notice: Some(Failed(message))),
      none,
    )
    UserClickedNew -> #(
      Model(..model, editing: Some(blank()), typing: "", notice: None),
      none,
    )
    UserClickedEdit(id) ->
      case model.route {
        Artists -> #(
          Model(
            ..model,
            editing: option.from_result(
              list.find(model.artists, fn(r) { r.id == id }),
            ),
            notice: None,
          ),
          none,
        )
        _ -> #(
          model,
          call(
            model,
            "GET",
            "/api/admin/artworks/" <> int.to_string(id),
            "",
            data.artwork_decoder(),
            GotRecord,
          ),
        )
      }
    UserTyped(name, value) -> #(
      edit(model, fn(r) { Record(..r, form: dict.insert(r.form, name, value)) }),
      none,
    )
    UserTypedSubject(typing) -> #(Model(..model, typing:), none)
    UserAddedSubject -> #(
      Model(
        ..edit(model, fn(r) {
          Record(..r, subjects: data.add_subject(r.subjects, model.typing))
        }),
        typing: "",
      ),
      none,
    )
    UserRemovedSubject(name) -> #(
      edit(model, fn(r) {
        Record(..r, subjects: list.filter(r.subjects, fn(s) { s != name }))
      }),
      none,
    )
    UserChoseFile -> #(Model(..model, busy: True, notice: None), {
      use dispatch <- effect.from
      use status, text <- upload("file", "/api/admin/images", model.csrf)
      dispatch(reply(status, text, data.image_decoder(), Uploaded))
    })
    UserTypedAlt(key, alt) -> #(
      edit(model, fn(r) {
        Record(
          ..r,
          images: list.map(r.images, fn(i) {
            case i.key == key {
              True -> Image(..i, alt:)
              False -> i
            }
          }),
        )
      }),
      none,
    )
    UserRemovedImage(key) -> #(
      edit(model, fn(r) {
        Record(..r, images: list.filter(r.images, fn(i) { i.key != key }))
      }),
      none,
    )
    UserSubmitted -> save(model)
    UserMarkedHandled(id) -> #(
      model,
      call(
        model,
        "POST",
        "/api/admin/inquiries/" <> int.to_string(id) <> "/handled",
        "",
        decode.success(Nil),
        fn(_) { Changed },
      ),
    )
    UserDeletedInquiry(id) ->
      case confirm("Delete this inquiry for good?") {
        True -> #(
          model,
          call(
            model,
            "DELETE",
            "/api/admin/inquiries/" <> int.to_string(id),
            "",
            decode.success(Nil),
            fn(_) { Changed },
          ),
        )
        False -> #(model, none)
      }
  }
}

// --- view -------------------------------------------------------------------

fn view(model: Model) -> Element(Msg) {
  html.div([], [
    html.h1([], [html.text(heading(model.route))]),
    case model.notice {
      Some(Saved(text)) -> html.p([a.role("status")], [html.text(text)])
      Some(Failed(text)) -> html.p([a.role("alert")], [html.text(text)])
      None -> element.none()
    },
    case model.route {
      Dashboard -> dashboard(model)
      Artworks | NewArtwork -> artworks(model)
      Artists -> artists(model)
      Inquiries -> inquiries(model)
      Analytics -> analytics(model)
      People ->
        table(
          "Signed-in visitors",
          [
            "Name", "Email", "Role", "Joined", "Last seen", "Saved works",
            "Works viewed", "Inquiries",
          ],
          model.rows,
          fn(_) { [] },
        )
    },
  ])
}

fn heading(route: Route) -> String {
  case route {
    Dashboard -> "Dashboard"
    Artworks | NewArtwork -> "Artworks"
    Artists -> "Artists"
    Inquiries -> "Inquiries"
    Analytics -> "Analytics"
    People -> "People"
  }
}

fn dashboard(model: Model) -> Element(Msg) {
  html.ul(
    [],
    list.map(model.summary, fn(s) {
      html.li([], [html.text(s.0 <> ": " <> int.to_string(s.1))])
    }),
  )
}

fn analytics(model: Model) -> Element(Msg) {
  html.div([], [
    html.h2([], [html.text("Visitors")]),
    html.p([], [
      html.text(
        "Last 30 days, without cookies. Your own visits are not counted. Search engine and other crawler visits: "
        <> int.to_string(model.bots),
      ),
    ]),
    ..list.map(model.report, fn(section) {
      let id = case section.title {
        "Top pages" -> [a.attribute("data-testid", "top-pages")]
        _ -> []
      }
      html.section(id, [
        html.h3([], [html.text(section.title)]),
        table(
          section.title,
          [section.heading, "Views", "Visitors"],
          section.rows,
          fn(_) { [] },
        ),
      ])
    })
  ])
}

fn button(label: String, msg: Msg, extra: List(a.Attribute(Msg))) {
  html.button([a.type_("button"), event.on_click(msg), ..extra], [
    html.text(label),
  ])
}

fn table(
  name: String,
  headings: List(String),
  rows: List(Row),
  actions: fn(Row) -> List(Element(Msg)),
) -> Element(Msg) {
  html.div([a.class("scroll")], [
    html.table([a.attribute("aria-label", name)], [
      html.thead([], [
        html.tr([], list.map(headings, fn(h) { html.th([], [html.text(h)]) })),
      ]),
      html.tbody(
        [],
        list.map(rows, fn(row) {
          let cells = list.map(row.cells, fn(c) { html.td([], [html.text(c)]) })
          let cells = case actions(row) {
            [] -> cells
            buttons -> list.append(cells, [html.td([], buttons)])
          }
          html.tr([], cells)
        }),
      ),
    ]),
  ])
}

fn inquiries(model: Model) -> Element(Msg) {
  table(
    "Inquiries",
    ["Date", "Name", "Email", "About", "Message", "Actions"],
    model.rows,
    fn(row) {
      [
        case row.done {
          True -> html.span([], [html.text("Handled ")])
          False -> button("Mark handled", UserMarkedHandled(row.id), [])
        },
        button("Delete", UserDeletedInquiry(row.id), []),
      ]
    },
  )
}

fn artists(model: Model) -> Element(Msg) {
  html.div([], [
    button("New artist", UserClickedNew, []),
    case model.editing {
      Some(record) -> artist_form(model, record.form)
      None -> element.none()
    },
    html.ul(
      [],
      list.map(model.artists, fn(r) {
        let name = data.field(r.form, "sort_name")
        html.li([], [
          html.text(name <> " "),
          button("Edit", UserClickedEdit(r.id), [
            a.attribute("aria-label", "Edit " <> name),
          ]),
        ])
      }),
    ),
  ])
}

fn input(form: Form, name: String, label: String) -> List(Element(Msg)) {
  [
    html.label([a.for(name)], [html.text(label)]),
    html.input([
      a.id(name),
      a.value(data.field(form, name)),
      event.on_input(UserTyped(name, _)),
    ]),
  ]
}

fn area(form: Form, name: String, label: String) -> List(Element(Msg)) {
  [
    html.label([a.for(name)], [html.text(label)]),
    html.textarea(
      [a.id(name), a.rows(4), event.on_input(UserTyped(name, _))],
      data.field(form, name),
    ),
  ]
}

fn select(
  form: Form,
  name: String,
  label: String,
  options: List(#(String, String)),
) -> List(Element(Msg)) {
  let chosen = data.field(form, name)
  [
    html.label([a.for(name)], [html.text(label)]),
    html.select(
      [a.id(name), event.on_change(UserTyped(name, _))],
      list.map(options, fn(o) {
        html.option([a.value(o.0), a.selected(o.0 == chosen)], o.1)
      }),
    ),
  ]
}

fn submit(model: Model) -> Element(Msg) {
  html.button([a.type_("submit"), a.disabled(model.busy)], [html.text("Save")])
}

fn artist_form(model: Model, form: Form) -> Element(Msg) {
  html.form(
    [event.on_submit(fn(_) { UserSubmitted })],
    list.flatten([
      input(form, "sort_name", "Sort name"),
      input(form, "display_name", "Display name"),
      input(form, "nationality", "Nationality"),
      input(form, "born", "Born"),
      input(form, "died", "Died"),
      area(form, "bio", "Biography"),
      [submit(model)],
    ]),
  )
}

fn artworks(model: Model) -> Element(Msg) {
  html.div([], [
    button("New artwork", UserClickedNew, []),
    case model.editing {
      Some(record) -> artwork_form(model, record)
      None -> element.none()
    },
    case model.route {
      NewArtwork -> element.none()
      _ ->
        table(
          "Artworks",
          ["Title", "Artist", "Status", "Actions"],
          model.rows,
          fn(row) {
            let title = case row.cells {
              [t, ..] -> t
              [] -> ""
            }
            [
              button("Edit", UserClickedEdit(row.id), [
                a.attribute("aria-label", "Edit " <> title),
              ]),
            ]
          },
        )
    },
  ])
}

/// Enter in the subject box adds a subject instead of saving the whole form.
fn on_enter(msg: Msg) -> a.Attribute(Msg) {
  event.advanced("keydown", {
    use key <- decode.field("key", decode.string)
    let handler = event.handler(msg, True, False)
    case key {
      "Enter" -> decode.success(handler)
      _ -> decode.failure(handler, "Enter")
    }
  })
}

fn artwork_form(model: Model, record: Record) -> Element(Msg) {
  let form = record.form
  let artist_options = [
    #("", "Choose an artist"),
    ..list.map(model.artists, fn(r) {
      #(int.to_string(r.id), data.field(r.form, "sort_name"))
    })
  ]
  let categories = [
    #("", "Choose a category"),
    #("prints", "Prints"),
    #("paintings", "Paintings"),
    #("works-on-paper", "Works on Paper"),
    #("sculpture", "Sculpture"),
    #("art-books", "Art Books"),
  ]
  let statuses = [
    #("draft", "Draft (only you)"),
    #("preview", "Collector preview"),
    #("available", "Available"),
    #("on_hold", "On hold"),
    #("sold", "Sold"),
  ]
  html.form(
    [event.on_submit(fn(_) { UserSubmitted })],
    list.flatten([
      input(form, "title", "Title"),
      select(form, "artist_id", "Artist", artist_options),
      select(form, "category", "Category", categories),
      input(form, "medium", "Medium"),
      input(form, "date_text", "Date"),
      input(form, "price", "Price (USD)"),
      [
        html.small([], [html.text("Leave empty for price on request.")]),
        html.label([a.for("subject")], [html.text("Subjects")]),
        html.input([
          a.id("subject"),
          a.value(model.typing),
          event.on_input(UserTypedSubject),
          on_enter(UserAddedSubject),
        ]),
        html.ul(
          [a.class("chips")],
          list.map(record.subjects, fn(name) {
            html.li([], [
              button(name <> " ×", UserRemovedSubject(name), [
                a.attribute("aria-label", "Remove " <> name),
              ]),
            ])
          }),
        ),
        html.label([a.for("file")], [html.text("Add an image")]),
        html.input([
          a.id("file"),
          a.type_("file"),
          a.accept(["image/jpeg", "image/png", "image/tiff", "image/webp"]),
          event.on_change(fn(_) { UserChoseFile }),
        ]),
        case model.busy {
          True -> html.p([], [html.text("Working…")])
          False -> element.none()
        },
        images(form, record.images),
      ],
      input(form, "dimensions", "Dimensions"),
      input(form, "edition", "Edition or state"),
      input(form, "signed", "Signature"),
      input(form, "condition", "Condition"),
      area(form, "provenance", "Provenance"),
      input(form, "refs", "Catalogue references"),
      area(form, "notes", "Notes"),
      [
        html.label([a.for("framed")], [html.text("Framed")]),
        html.input([
          a.id("framed"),
          a.type_("checkbox"),
          a.checked(data.field(form, "framed") == "on"),
          event.on_check(fn(on) {
            UserTyped("framed", case on {
              True -> "on"
              False -> ""
            })
          }),
        ]),
      ],
      select(form, "status", "Status", statuses),
      [submit(model)],
    ]),
  )
}

fn images(form: Form, images: List(Image)) -> Element(Msg) {
  let title = string.trim(data.field(form, "title"))
  let fallback = case title {
    "" -> "Uploaded artwork image"
    _ -> title
  }
  html.ul(
    [a.class("thumbs")],
    list.map(images, fn(i) {
      let alt = case i.alt {
        "" -> fallback
        text -> text
      }
      html.li([], [
        html.img([a.src(i.url), a.alt(alt), a.width(160)]),
        html.label([a.for("alt-" <> i.key)], [html.text("Description")]),
        html.input([
          a.id("alt-" <> i.key),
          a.value(i.alt),
          event.on_input(UserTypedAlt(i.key, _)),
        ]),
        button("Remove image", UserRemovedImage(i.key), []),
      ])
    }),
  )
}

// --- browser ----------------------------------------------------------------

@external(javascript, "./admin_ffi.mjs", "takeRoot")
fn take_root() -> Result(String, Nil)

@external(javascript, "./admin_ffi.mjs", "path")
fn path() -> String

@external(javascript, "./admin_ffi.mjs", "confirm")
fn confirm(question: String) -> Bool

@external(javascript, "./admin_ffi.mjs", "request")
fn request(
  method: String,
  url: String,
  body: String,
  csrf: String,
  done: fn(Int, String) -> Nil,
) -> Nil

@external(javascript, "./admin_ffi.mjs", "upload")
fn upload(
  input: String,
  url: String,
  csrf: String,
  done: fn(Int, String) -> Nil,
) -> Nil
