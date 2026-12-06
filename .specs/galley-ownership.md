# galley: from derived code to our own

- **Document version:** `0.1.0`
- **Status:** Draft, for the owner's review.

## 1. Decision

galley is an independent project. It began from boxes and glue (BSD-3-Clause, Patrick Gundlach and contributors) and keeps its credit in `LICENSE`, `NOTICE.md` and `licenses/` for as long as any of that code remains. The GitHub fork link is detached, and the inherited code is replaced or improved one file at a time until it is ours.

## 2. Rules

1. **A file changes hands when it is rewritten, not when it is edited.** A file whose content is substantially new (a rewrite from the behaviour, not a patch of the old text) drops the upstream copyright line; a file that is only patched keeps it. The owner decides each case in review.
2. **The notice follows the code.** `NOTICE.md` lists the inherited directories; when a directory has no inherited file left, its entry goes. The licence texts in `licenses/` stay as long as one file needs them. Credit in the README stays.
3. **Order by value, not by size.** Replace first what the AsciiDoc tool needs or what is wrong: the page builder (`pkg/typeset/flow`, already new), the public API (`.specs/galley-public-api.md`), the globals, error handling, the audit's "must fix" list. Leave what works and is isolated (`pkg/text/bidi`, `svgreader`, math, the PDF writer) until there is a reason.
4. **Each replacement is tested first** with the existing tests as the oracle, and ends at 80% coverage (`AGENTS.md` rule 15).
5. **Measure it.** `tools/ownership` (to write) reports, per directory, the lines in files that still carry an upstream copyright line, so progress is a number.

## 3. Detaching the GitHub fork

GitHub detaches a fork only through its Support. The request names the repository, says it is now independent, and asks to leave the fork network (the history is kept; the pull-request link to the upstream goes).
