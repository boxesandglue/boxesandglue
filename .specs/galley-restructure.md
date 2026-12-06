# galley: one repository for the library and the publishing command

- **Document version:** `0.1.0`
- **Status:** Draft; step 1 (the move) is done and merged (PR #14), step 2 (the revised specification, `.specs/galley_specification.md`) is up for approval. The owner decided the shape on 2026-12-06 and, the same day, dropped plugins. Names are open (OI-1).
- **Module:** `github.com/dihedron/galley`, BSD-3-Clause for the whole repository (see `LICENSE`)

## 1. Why

The repository held the typesetting library (derived from boxes and glue). A second repository, `asciidox`, held only the specification of an AsciiDoc publishing tool that would use it. The owner's decision: one repository. The library code is `pkg/` (public, for programs outside) and `internal/` (private). The command turns AsciiDoc into documents, and each output format, HTML and PDF first, is a renderer built into the command behind one interface. There are no plugins.

## 2. Decisions

| ID | Decision | Rationale |
| :--- | :--- | :--- |
| ADR-1 | One module, one licence: BSD-3-Clause, as the library, which is a derivative work and cannot be relicensed. The new code (parser, command, plugins) is the owner's own work under the same licence; `asciidox` had said MIT | One module and one `LICENSE` are simpler than two; the third-party notices stay in `licenses/` |
| ADR-2 | Typesetting packages are `pkg/<name>`, flat, as they are today; the two copied libraries (`gofpdi`, `pdfdisassembler`) and `nodearena` are `internal/` | A program outside may typeset PDF; nobody outside needs the PDF importer or reader |
| ADR-3 | Every renderer, HTML and PDF first, is built into the command and implements one interface (`pkg/render`). There are no plugins: no `go-plugin`, no gRPC, no external renderer executables. This returns to ADR-4 of `galley_specification.md` and drops its §6.4 and the plugin parts of §4, §8 and the threat model | The owner's choice: one static binary, no process boundary, no protocol to keep stable, nothing to discover or verify at run time |
| ADR-4 | The interface is the extension point: a new format is a new package that implements `render.Renderer` and is registered in the command. `pkg/render` is public, so a program that imports galley as a library can use or implement it too | A new format needs a rebuild, which is the price of ADR-3; the interface keeps the parser and the renderers apart, and the two renderers in the repository prove it. The interface is process-agnostic by design: `Request` is plain data (the syntax tree and typed options, no callbacks, channels or shared pointers), all I/O goes through `Host`, and renderers are found by name in a registry. Out-of-process renderers (`go-plugin`, as in the asciidox specification §6.4) can then be added later as a second registration path with an adapter, and the built-in renderers do not change |
| ADR-5 | The PDF renderer is built on the library in `pkg/` (`pkg/typeset/flow`, `pkg/typeset/frontend`, `pkg/pdf`). This answers OI-1 of the asciidox specification: no outside PDF library | The library exists, and it is the reason for the project |

Consequence of ADR-3: a release is one binary. Renderers share the process, so each must guard against a hostile document itself (the safe mode of the asciidox specification, enforced through `Host`), and a crash in one takes the command down: renderers return errors, never panic, and the command recovers at the renderer boundary.

## 3. Layout

```
cmd/galley/                  the command (name open)
pkg/asciidoc/, pkg/asciidoc/ast/   parser and syntax tree
pkg/render/                  the renderer interface, Host, registry, conformance suite
pkg/render/{html5,pdf,man,text}/   the renderers
pkg/typeset/{bag,color,node,font,document,frontend,flow}   the box-and-glue engine
pkg/text/{textshape,bidi,hyphenation,lang}                 text processing
pkg/pdf/, pkg/svgreader/     the PDF writer and the SVG reader
internal/command/, preprocessor, lexer, parser, inline, resolver,
    safepath, config                             the command
internal/gofpdi, pdfdisassembler, nodearena      private library parts
patterns/, testdata/, licenses/, docs/, packaging/, .specs/
```

Old path to new path, as done in step 1:

| Old | New |
| :--- | :--- |
| `backend/{bag,color,document,font,lang,node}` | `pkg/{bag,color,document,font,lang,node}` |
| `backend/text/bidi` | `pkg/text/bidi` |
| `frontend` (with `math`, `mathml`, `pdfdraw`) | `pkg/typeset/frontend` |
| `flow`, `pdf`, `svgreader`, `hyphenation`, `textshape` | `pkg/…` |
| `gofpdi`, `pdfdisassembler` | `internal/…` |

## 4. Steps

Each step is a pull request that builds and passes the tests.

1. **The move** (this branch): packages under `pkg/` and `internal/`, imports, paths in tests and configuration, the asciidox specifications into `.specs/`.
2. **Revise the asciidox specification** for ADR-1 to ADR-5: drop §6.4 and the plugin parts of §4, §8, §12 and §13, move the structure to §3 above; review by the owner; pick the name (OI-1).
3. **Renderer interface**: `pkg/render` (Renderer, Host, registry, diagnostics), the text renderer and a conformance suite every renderer passes.
4. **Parser and syntax tree** (`pkg/asciidoc`), per the specification, with the TCK.
5. **HTML renderer** (`pkg/render/html5`).
6. **PDF renderer** (`pkg/render/pdf`), on `pkg/typeset/flow`; the remaining page builder slices (footnotes, floats, columns) are its requirements.
7. **The library API redesign** of `.specs/galley-public-api.md`, which continues in parallel.

## 5. Acceptance

- **AC-1** `go build ./...` and `go test ./...` pass; no package remains at the old paths.
- **AC-2** `make lint`, `make vuln` and CI pass with the new paths (`.golangci.yml`, `sonar-project.properties`).
- **AC-3** A program outside the module can import every `pkg/` package and cannot import `internal/`.
- **AC-4** (steps 3 to 6) `galley` converts a document to HTML and to PDF; an unknown output format is a clear error; the conformance suite passes for each renderer.

## 6. Open issues

| ID | Question | Proposal |
| :--- | :--- | :--- |
| OI-1 | (closed) The name | `galley`, chosen on 2026-12-06 over `quarto` (Posit's publishing system) and `folio` (a Go PDF library of that name exists) |
| OI-2 | Archive the `asciidox` repository after step 2 | yes |
