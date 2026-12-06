# galley: one repository for the library and the publishing command

- **Document version:** `0.1.0`
- **Status:** Draft; step 1 (the move) is done in the branch `restructure`. The owner decided the shape on 2026-12-06. Names are open (OI-1).
- **Module:** `github.com/dihedron/galley`, BSD-3-Clause for the whole repository (see `LICENSE`)

## 1. Why

The repository held the typesetting library (a fork of boxes and glue). A second repository, `asciidox`, held only the specification of an AsciiDoc publishing tool that would use it. The owner's decision: one repository. The library code is `pkg/` (public, for programs outside) and `internal/` (private). The command turns AsciiDoc into documents, and every output format, HTML and PDF included, is a separate plugin.

## 2. Decisions

| ID | Decision | Rationale |
| :--- | :--- | :--- |
| ADR-1 | One module, one licence: BSD-3-Clause, as the library, which is a derivative work and cannot be relicensed. The new code (parser, command, plugins) is the owner's own work under the same licence; `asciidox` had said MIT | One module and one `LICENSE` are simpler than two; the third-party notices stay in `licenses/` |
| ADR-2 | Typesetting packages are `pkg/<name>`, flat, as they are today; the two copied libraries (`gofpdi`, `pdfdisassembler`) and `nodearena` are `internal/` | A program outside may typeset PDF; nobody outside needs the PDF importer or reader |
| ADR-3 | Every renderer, HTML and PDF too, is a plugin: an executable `galley-render-<name>`, run by `hashicorp/go-plugin` over gRPC. This reverses ADR-5 of `asciidox_specification.md` ("HTML and PDF are compiled in") | The owner's choice: renderers are added, replaced and updated without rebuilding the command; the command stays small and has no typesetting dependencies |
| ADR-4 | The plugin contract (`pkg/render`) is public: a third party writes a renderer with the same SDK that the HTML and PDF plugins use | One contract, tested by the two plugins in the repository |
| ADR-5 | The PDF renderer is built on the library in `pkg/` (`pkg/flow`, `pkg/frontend`, `pkg/pdf`). This answers OI-1 of the asciidox specification: no outside PDF library | The library exists, and it is the reason for the project |

Consequence of ADR-3: a release is the command plus a directory of plugins. The command looks for plugins in the directories named by its configuration or command line, and in `../lib/galley/plugins` next to its own executable (an addition to FR-23, which forbids the current and document directories). The packages put them together.

## 3. Layout

```
cmd/galley/                  the command (name open)
cmd/galley-render-html/      the HTML plugin
cmd/galley-render-pdf/       the PDF plugin
cmd/galley-render-text/      the sample plugin and test double
api/proto/, api/gen/         the plugin contract and its generated code
pkg/asciidoc/, pkg/asciidoc/ast/   parser and syntax tree
pkg/render/                  the renderer interface and the plugin SDK (Serve)
pkg/bag, color, document, flow, font, frontend, lang, node, pdf,
    svgreader, hyphenation, textshape, bidi      the typesetting library
internal/command/, preprocessor, lexer, parser, inline, resolver,
    pluginmgr, safepath, config                  the command
internal/gofpdi, pdfdisassembler, nodearena      private library parts
patterns/, testdata/, licenses/, docs/, packaging/, .specs/
```

Old path to new path, as done in step 1:

| Old | New |
| :--- | :--- |
| `backend/{bag,color,document,font,lang,node}` | `pkg/{bag,color,document,font,lang,node}` |
| `backend/text/bidi` | `pkg/bidi` |
| `frontend` (with `math`, `mathml`, `pdfdraw`) | `pkg/frontend` |
| `flow`, `pdf`, `svgreader`, `hyphenation`, `textshape` | `pkg/…` |
| `gofpdi`, `pdfdisassembler` | `internal/…` |

## 4. Steps

Each step is a pull request that builds and passes the tests.

1. **The move** (this branch): packages under `pkg/` and `internal/`, imports, paths in tests and configuration, the asciidox specifications into `.specs/`.
2. **Revise the asciidox specification** for ADR-1 to ADR-5: sections 4, 6, 8, 10; review by the owner; pick the name (OI-1).
3. **Plugin contract**: `api/proto`, `pkg/render`, the plugin host in `internal/pluginmgr`, and `galley-render-text`, with the conformance suite.
4. **Parser and syntax tree** (`pkg/asciidoc`), per the specification, with the TCK.
5. **HTML plugin.**
6. **PDF plugin**, on `pkg/flow`; the remaining page builder slices (footnotes, floats, columns) are its requirements.
7. **The library API redesign** of `.specs/galley-public-api.md`, which continues in parallel.

## 5. Acceptance

- **AC-1** `go build ./...` and `go test ./...` pass; no package remains at the old paths.
- **AC-2** `make lint`, `make vuln` and CI pass with the new paths (`.golangci.yml`, `sonar-project.properties`).
- **AC-3** A program outside the module can import every `pkg/` package and cannot import `internal/`.
- **AC-4** (steps 3 to 6) `galley` converts a document to HTML and to PDF with the plugins from the plugin directory and fails with a clear error when a plugin is missing.

## 6. Open issues

| ID | Question | Proposal |
| :--- | :--- | :--- |
| OI-1 | The name of the command and of the repository (`galley`, `folio`, `quarto`, ...); it appears in the module path, the binary, `galley-render-*` and the plugin protocol | The owner picks it before step 3; renaming a module is mechanical |
| OI-2 | Archive the `asciidox` repository after step 2 | yes |
| OI-3 | A plugin pays a process start and a serialisation of the tree for each conversion; is that acceptable for large documents? | FR-25 chunked streams; measure in step 5 and keep the PDF plugin's work in the plugin |
