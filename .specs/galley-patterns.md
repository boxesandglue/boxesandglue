# galley: hyphenation patterns as files

- **Document version:** `0.1.0`
- **Status:** Approved by the owner in conversation; implemented in the branch `patterns-as-files`.

## 1. Why

Some of the 46 pattern sets are GPL, LGPL or MPL, and one states no licence. Embedding 39 of them and shipping 7 beside the library made two kinds of language and a binary whose licence depended on the language. The owner's decision: treat every language alike.

## 2. Requirements

- **FR-1** The library embeds no pattern. `frontend` has no `go:embed`.
- **FR-2** `patterns/` at the top of the repository holds, for each language, `<tag>.txt` (the patterns) and `LICENSE-<tag>.md` (the licence of that set), and `README.md` (the index). `patterns/licences/` has the full text of the licences the notices name.
- **FR-3** `<tag>` is the lower-case BCP 47 tag with `-`: `it`, `en-us`, `sr-cyrl`. The tag of a document (`it-IT`, `it_IT`, any case) is normalised the same way. A tag with more parts falls back to its language: `en-AU` to `en`.
- **FR-4** A program names the directories with `frontend.AddPatternDir`. The first directory that has the file wins. With no directory, or no file, the language has no patterns and is set without hyphenation, as for a script that has none. `IsHyphenationSupported` tells.
- **FR-5** The tag comes from a document, so it is checked before a file name is made of it: only `a-z`, `0-9` and `-`, no empty part. A tag that does not match has no patterns. No path outside the directory is ever read.
- **FR-6** A test checks that every `<tag>.txt` has a `LICENSE-<tag>.md` and a row in `README.md`, and the reverse.
- **FR-7** `make patterns` writes `dist/galley-patterns.tar.gz` with the directory.

## 3. Not in scope

The Romanian set states no licence (`[None]`). It stays, marked as such in its `LICENSE-ro.md`, until the maintainers are asked.
