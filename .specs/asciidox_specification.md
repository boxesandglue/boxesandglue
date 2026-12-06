# Architectural & Technical Specification: `asciidox`, a native Go AsciiDoc publishing tool

- **Document Version:** `0.1.0`
- **Status:** Draft, for review; not yet approved for implementation. Moved into the galley repository on 2026-12-06; `.specs/galley-restructure.md` supersedes §6.4 (no plugins: the renderers stay built in, behind the one interface), §8 (structure) and the module and licence lines (one module, BSD-3-Clause) (`AGENTS.md`, rule 1)
- **Target stack:** Go 1.27.4+, no cgo, `github.com/jessevdk/go-flags`, `log/slog`, `github.com/hashicorp/go-plugin` over gRPC
- **Module:** `github.com/dihedron/asciidox` (MIT)

## 0. Document conventions

**MUST**, **SHOULD** and **MAY** are used as in RFC 2119 / RFC 8174.

| Prefix | Meaning |
| :--- | :--- |
| `FR-nn`, `NFR-nn` | Functional and non-functional requirement |
| `ADR-nn` | Architectural decision |
| `INV-nn` | System invariant; each MUST have at least one automated test |
| `T-nn` | Threat |
| `AC-nn` | Acceptance scenario |
| `OI-nn` | Open issue, to decide before implementing the affected component |

## 1. Problem statement

Publishing AsciiDoc today requires a Ruby runtime (Asciidoctor), plus further gems for PDF. `asciidox` is a single static Go binary that parses AsciiDoc into a typed syntax tree and renders it to HTML, PDF and other formats. New output formats are added as out-of-process plugins, without rebuilding the tool.

## 2. Goals and non-goals

### Goals
- G1. A parser that produces a typed, source-located syntax tree, usable as a Go library.
- G2. Language behaviour compatible with the official AsciiDoc documentation and with Asciidoctor.
- G3. Native HTML5 and PDF output, with no external runtime or program.
- G4. Third-party renderers through `hashicorp/go-plugin`.
- G5. Safe processing of untrusted documents.

### Non-goals (v1)
- Byte-for-byte equality with Asciidoctor's HTML.
- Ruby extensions, Tilt templates, or the Asciidoctor Ruby API.
- Extension plugins (custom macros, preprocessors, tree processors). Only renderers are pluggable.
- DocBook and manpage renderers (candidates for later, possibly as plugins).
- Diagram generation (`asciidoctor-diagram`), and math typesetting in PDF.
- Compat mode (legacy AsciiDoc.py syntax).
- Complex-script shaping and right-to-left layout in PDF.
- Server mode, watch mode, live preview.
- Windows and macOS packaging (tier 1 is Linux amd64/arm64).

## 3. Language sources

The language is not yet formally specified, so the sources are ranked. When they disagree, the higher one wins, and the disagreement is recorded in `docs/compatibility.md` with a test.

| Rank | Source | State on 2026-12-05 |
| :--- | :--- | :--- |
| 1 | Eclipse AsciiDoc Language Specification, ASG schema and TCK ([asciidoc-lang](https://gitlab.eclipse.org/eclipse/asciidoc-lang/asciidoc-lang) at `d60cfda`, [asciidoc-tck](https://gitlab.eclipse.org/eclipse/asciidoc-lang/asciidoc-tck) at `b2fcd09`) | Early: a few specification pages and about twenty TCK cases (version 1.0.0-alpha.0) |
| 2 | Official language documentation (`docs/` in `asciidoc-lang`, published at <https://docs.asciidoctor.org/asciidoc/latest/>, CC BY 4.0) | The main written description of the language |
| 3 | Asciidoctor source and tests (local clone, `2.1.0.alpha.0`) | The de facto definition of every edge case |

- **FR-1** Upstream revisions MUST be pinned by commit; moving a pin is a reviewed change.
- **FR-2** Code or data derived from Asciidoctor (rules, stylesheet, locale attributes) MUST carry its MIT copyright notice. Upstream test material MUST NOT be copied into the repository before its licence is checked.

Principal reference files: `lib/asciidoctor/reader.rb` (preprocessor), `parser.rb` (blocks), `substitutors.rb` (inline), `rx.rb` (grammar patterns), `table.rb`, `attribute_list.rb`, `path_resolver.rb`, `converter/html5.rb`.

## 4. Architecture

```
 source ──► preprocessor ──► line lexer ──► block parser ──► inline lexer/parser
            include, ifdef     line tokens     block tree        inline nodes
                  ▲                                 │
                  └──── attribute state ◄───────────┘
                                                    │
                                          resolver (IDs, xrefs, TOC,
                                          numbering, footnotes, index)
                                                    │
                                                    ▼
                                               ast.Document
                              ┌──────────────┬──────┴───────┬────────────────┐
                            html5           pdf          asg/json     plugin host ──gRPC──► renderer plugin
                         (in-process)   (in-process)   (in-process)
```

### 4.1 Parsing

AsciiDoc is context sensitive: the meaning of a line depends on the enclosing block, on the attributes defined so far and on preprocessor directives. There is therefore no context-free token stream followed by a grammar. The lexer and parser are separate components, but the parser drives the lexer.

- **FR-3 Preprocessor.** A pull-based reader that handles `include::` (with `lines`, `tags`, `leveloffset`, `indent`), `ifdef`, `ifndef`, `ifeval` and `endif`, front matter skipping and line normalization. It evaluates a directive only when the parser consumes that line, because earlier lines change attributes. Every line keeps its origin (file, line).
- **FR-4 Line lexer.** Classifies a line (blank, comment, attribute entry, block title, attribute list, anchor, section title, delimiter, list marker, table separator, block macro, text) according to the mode the parser is in. In a verbatim block only the closing delimiter is significant.
- **FR-5 Block parser.** Hand-written recursive descent, covering the constructs of §5.
- **FR-6 Inline lexer and parser.** Hand-written scanners that apply the substitution steps in Asciidoctor's order (passthrough extraction, special characters, quotes, attributes, replacements, macros, post replacements, passthrough restore) to a **node sequence**, never to an output-format string. The `subs` attribute selects and reorders steps.
- **FR-7** Special characters are not escaped in the tree. Escaping belongs to each renderer.
- **FR-8** Parsing never fails because of markup. Unrecognized or unbalanced markup becomes text, with a diagnostic where Asciidoctor warns. Errors are returned only for I/O, resource limits, security refusals and cancellation.
- **FR-9** Diagnostics carry severity, code, message, file, line and column.

### 4.2 Syntax tree (`pkg/asciidoc/ast`)

- **FR-10** Typed nodes, block and inline, each with its source location. Block nodes carry ID, title, reftext, style, roles, options, attributes and the effective substitutions.
- **FR-11** The tree is format-neutral and self-contained: a renderer MUST NOT need to re-parse text or know the order in which attributes were set. Values that depend on position (attribute values, section and caption numbers) are resolved onto the nodes.
- **FR-12** The tree MUST be serializable without loss to protobuf (for plugins) and to JSON (for inspection).
- **FR-13** The Eclipse ASG is a **projection** of the tree, not the tree itself: it omits information renderers need. `asciidox` provides a TCK adapter that emits it.

### 4.3 Resolver

A second pass over the complete tree assigns auto-generated IDs (`idprefix`, `idseparator`), resolves cross references including forward and inter-document ones, builds the table of contents, numbers sections, figures and tables, and collects footnotes, bibliography and index terms.

## 5. Language coverage (v1)

All of the following MUST be supported:

| Area | Constructs |
| :--- | :--- |
| Document | Header, title and subtitle, authors, revision line, attribute entries, preamble, doctypes `article`, `book`, `inline` |
| Sections | Atx and setext titles, levels, discrete headings, special sections, parts, `leveloffset` |
| Blocks | Paragraphs, admonitions, listing, literal, source, example, sidebar, quote, verse, open, pass, stem, collapsible, masquerading, breaks, comments |
| Lists | Unordered, ordered, checklist, description, Q&A, callout, nesting and continuation |
| Tables | PSV, CSV, TSV, DSV; column and cell specs; spans; header and footer; nested tables; AsciiDoc cells |
| Inline | Constrained and unconstrained formatting, smart quotes, passthroughs, replacements, character references, hard breaks |
| Macros | Links, URLs, `xref` and `<<>>`, anchors, image, icon, audio, video, footnote, index term, `kbd`, `btn`, `menu`, stem, `toc` |
| Metadata | Attribute lists, shorthand (`#id.role%option`), block titles, anchors |
| Directives | Include and conditional directives (§4.1) |
| Attributes | Intrinsic and built-in attributes, counters, locale attribute sets |

`doctype=manpage` is deferred with the manpage renderer.

## 6. Rendering

### 6.1 Renderer contract (`pkg/render`)

```go
type Renderer interface {
    Info(ctx context.Context) (Info, error) // name, version, extensions, options, capabilities
    Render(ctx context.Context, req Request, host Host) error
}

type Host interface {
    Asset(ctx context.Context, ref string) (io.ReadCloser, error)  // images, fonts, stylesheets
    Create(ctx context.Context, name string) (io.WriteCloser, error) // one or more output files
    Report(d Diagnostic)
}
```

`Request` holds the document tree and the renderer options. Built-in and plugin renderers implement the same interface (**ADR-4**).

- **FR-14** Renderers read inputs and write outputs only through `Host`, which enforces the safe mode and confines output to the destination directory.
- **FR-15** A renderer that meets a node it does not support MUST report a diagnostic and render the node's text content; it MUST NOT drop content silently.

### 6.2 HTML5 renderer

- **FR-16** Semantic HTML5 with the same element structure and CSS class names as Asciidoctor, so existing stylesheets work.
- **FR-17** Standalone or embedded output; embedded or linked stylesheet (default: Asciidoctor's); `data-uri`; docinfo files; TOC placements; icons as text, font or image.
- **FR-18** Server-side syntax highlighting with `github.com/alecthomas/chroma`; STEM through MathJax markup.

### 6.3 PDF renderer

- **FR-19** Native Go: no headless browser, TeX or external converter.
- **FR-20** Page size and margins, title page, TOC with page numbers, outline bookmarks, internal and external links, running header and footer, footnotes, tables spanning pages with repeated header, highlighted source blocks, PNG, JPEG and SVG images, embedded and subsetted fonts.
- **FR-21** A YAML theme file sets fonts, sizes, colours and spacing. It is not compatible with `asciidoctor-pdf` themes.
- The PDF layout library is **OI-1**, decided by a spike. It is the largest technical risk in this specification.

### 6.4 Renderer plugins

- **FR-22** Plugins are executables named `asciidox-render-<name>`, run by `go-plugin` over gRPC, with handshake cookie, protocol version and automatic mutual TLS.
- **FR-23** Plugins are discovered only in directories named by the configuration, the command line or the documented defaults (`~/.local/lib/asciidox/plugins`, `/usr/lib/asciidox/plugins`). Never in the current or document directory.
- **FR-24** The configuration MAY pin a plugin's SHA-256 (go-plugin `SecureConfig`); a mismatch refuses to start it.
- **FR-25** The document tree and files are sent in chunked streams, so document size is not bound by the gRPC message limit.
- **FR-26** `Host` is served back to the plugin through the go-plugin broker.
- **FR-27** A plugin crash or timeout fails that conversion with a clear error and leaves no partial output.
- **FR-28** A plugin MUST NOT replace a built-in renderer name.
- **FR-29** `pkg/render` offers a `Serve` function, so a plugin author writes only a `Renderer`. A sample plugin (`asciidox-render-text`) and a conformance suite ship with the project.

The protobuf contract lives in `api/proto`. Before v1.0.0 it has no compatibility guarantee; a version mismatch is refused at handshake.

## 7. Command line

`<object> <verb>`, with `go-flags`, as in the sibling projects.

```
asciidox document convert [-b html5] [-o OUT | -D DIR] [-a name[=value]] [-S MODE] [--theme FILE] FILE...
asciidox document parse   [--format ast|asg] FILE
asciidox document check   [--failure-level warn|error] FILE...
asciidox renderer list
asciidox renderer show NAME
asciidox version [--verbose]
```

- **FR-30** `-` reads from standard input; `-o -` writes to standard output.
- **FR-31** Exit codes: `0` success, `1` conversion or check failure, `2` usage error.
- **FR-32** Diagnostics and logs go to standard error only.
- **FR-33** An optional `asciidox.yaml` sets default attributes, safe mode, plugin directories, checksums and renderer options. A command-line value overrides it. A configuration file found beside a document is never loaded implicitly.

## 8. Project structure

The layout and build tooling follow `ligo`, `veho` and `devstack-mcp-server`.

```
asciidox/
├── api/proto/, api/gen/          plugin contract and generated code
├── cmd/asciidox/                 main.go, command/commands.go
├── cmd/asciidox-render-text/     sample plugin
├── cmd/asciidox-tck-adapter/     ASG adapter for the TCK
├── internal/command/{document,renderer,version}/
├── internal/{preprocessor,lexer,parser,inline,resolver}/
├── internal/render/{html5,pdf}/  built-in renderers
├── internal/{pluginmgr,safepath,config}/
├── pkg/asciidoc/                 public API: Parse, options
├── pkg/asciidoc/ast/             syntax tree
├── pkg/render/                   renderer interface and plugin SDK
├── pkg/metadata/                 build metadata
├── test/                         corpus, golden files
├── docs/, packaging/, .specs/
├── Makefile, go.mk, help.mk, release.mk, custom.mk
└── .golangci.yml, .goreleaser.yaml, codecov.yml, .gitleaks.toml, CLAUDE.md
```

## 9. Non-functional requirements

Numbers are proposals to confirm.

- **NFR-1** A 10,000-line document converts to HTML in under 200 ms and to PDF in under 3 s on a current 4-core machine.
- **NFR-2** Parsing time grows linearly with input size.
- **NFR-3** Same input, options and version give identical output; timestamps honour `SOURCE_DATE_EPOCH`.
- **NFR-4** The library is safe for concurrent conversions and honours `context.Context`.
- **NFR-5** Static Linux amd64/arm64 binaries, no cgo.

## 10. Decisions

| ADR | Decision | Rationale | Rejected |
| :--- | :--- | :--- | :--- |
| 1 | Hand-written lexer and parsers | The language is context sensitive; precise locations and diagnostics | PEG generator (used by the official specification for exposition, not required of implementations) |
| 2 | No transliteration of `rx.rb` | Go's RE2 lacks the look-around and back-references many of those patterns use; RE2 also gives linear matching | A backtracking regexp library |
| 3 | Inline markup becomes a tree | Renderers other than HTML need structure | Asciidoctor's string-to-string substitution |
| 4 | One renderer interface for built-ins and plugins | One contract to test; built-ins prove it is sufficient | Private interfaces for HTML and PDF |
| 5 | HTML and PDF are compiled in | A single binary does the common work | Shipping them as plugins |
| 6 | Own tree, with the ASG as a projection | The ASG is incomplete and still changing | ASG as internal model |

**Consequence of ADR-3:** Asciidoctor can emit improperly nested markup (for example `*a _b* c_`), which a tree cannot express. `asciidox` nests properly and documents each such divergence.

## 11. System invariants

- **INV-1** No input makes the library panic.
- **INV-2** No input causes unbounded time, memory or recursion.
- **INV-3** At safe mode `safe` or above, no file outside the base directory is read, symbolic links included.
- **INV-4** No output file is created outside the destination directory.
- **INV-5** No network access happens unless `allow-uri-read` is set by the caller (never by the document).
- **INV-6** Text from the document never reaches HTML unescaped, except through passthrough constructs.
- **INV-7** A failed conversion leaves no partial output file.

## 12. Threat model

**Assets:** files and network of the machine running `asciidox`; readers of the published output; integrity of the output. **Untrusted:** documents, included files, images, SVG, themes received with a document. **Trusted:** the user, the configuration, and installed plugins.

| ID | Threat | Mitigation |
| :--- | :--- | :--- |
| T-01 | Include, image or data URI reads secrets (traversal, symlinks) | Safe modes; one path resolver used by all reads, opening through `os.Root` (INV-3) |
| T-02 | Server-side request forgery through URI includes or images | Off by default (INV-5); size and time limits; refuse loopback and link-local addresses |
| T-03 | Denial of service: include cycles, deep nesting, attribute expansion bombs, huge tables or spans | Limits on include depth and count, nesting, attribute value size, expanded size, table cells; deadline |
| T-04 | Malicious image or font exhausts memory in PDF rendering | Check dimensions and size before decoding; no external entities in SVG |
| T-05 | Script injection in HTML (passthroughs, `javascript:` links, inline SVG, docinfo) | Escaping (INV-6); at `safe` and above, unsafe URL schemes are refused. Passthroughs are a language feature: `--no-passthrough` is **OI-4** |
| T-06 | Document raises its own privileges through attributes | Attributes that control safety, paths, backend and plugins are locked from document content |
| T-07 | Malicious or substituted plugin | Restricted discovery (FR-23), checksum pinning (FR-24), no built-in override (FR-28) |
| T-08 | Plugin escapes the destination or the safe mode through `Host` | Every `Host` call is validated by the core |

**Residual risk:** a plugin is native code running as the user. `Host` limits what an honest plugin does, not what a hostile one can do. Installing a plugin means trusting it. SECURITY: safe modes are not a sandbox.

Safe modes follow Asciidoctor: `unsafe`, `safe`, `server`, `secure`. The proposed default is `safe` for the command line and `secure` for the library (**OI-2**).

## 13. Verification and acceptance

- Unit tests written before the code (`AGENTS.md`, rule 4).
- **TCK:** the official suite run through the adapter at the pinned commit.
- **Differential tests:** a feature-by-feature corpus converted by both `asciidox` and the pinned Asciidoctor, comparing normalized HTML. Golden files are committed, so Ruby is needed only to regenerate them.
- **Fuzzing:** preprocessor, block parser, inline parser, attribute list parser, table parser, path resolver, tree decoding.
- **Benchmarks:** NFR-1 and NFR-2.
- **Renderer conformance suite:** run against built-ins and the sample plugin.

| ID | Acceptance scenario |
| :--- | :--- |
| AC-01 | Every TCK test of the pinned revision passes |
| AC-02 | Every §5 construct has a differential test that matches, or a documented divergence |
| AC-03 | The Asciidoctor documentation sources and `data/reference/syntax.adoc` convert to HTML and PDF without panic or unexplained diagnostic |
| AC-04 | A sample book converts to a PDF with every FR-20 feature, checked by text extraction and page inspection |
| AC-05 | The sample plugin is built outside the main module, installed, listed and used |
| AC-06 | A killed or hanging plugin gives a clear error and no partial output |
| AC-07 | Hostile documents for T-01 to T-06 are refused or bounded at each safe mode |

## 14. Open issues

| ID | Question | Proposal |
| :--- | :--- | :--- |
| OI-1 | PDF layout library, or own layout engine over a low-level PDF writer? | Spike comparing maintained Go libraries against FR-20, before planning the PDF renderer |
| OI-2 | Default safe mode of the command line (Asciidoctor's is `unsafe`) | `safe` |
| OI-3 | Precedence when the Eclipse specification and Asciidoctor disagree | Specification first (§3), even if existing documents render differently |
| OI-4 | Option to disable passthroughs | Add it |
| OI-5 | Must a plugin checksum be mandatory? | Optional |
| OI-6 | Scope of v1: is anything in §2 non-goals required, or can anything in §5 wait? | As written |
| OI-7 | Differential testing needs Ruby in CI | Only in a golden-regeneration job |
| OI-8 | The name `asciidox` is too close to AsciiDoc and Asciidoctor | The owner will pick another (folio, quarto, ...); the name appears in the module path, binary, plugin protocol and this document, so rename before implementation starts |
