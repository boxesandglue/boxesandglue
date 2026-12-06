#!/usr/bin/env bash
# Runs the AsciiDoc TCK against galley and checks galley's ASG against the
# schema of the AsciiDoc Language. It needs git, node and npm, and fetches the
# TCK and the language repository into a scratch directory.
#
#   tools/tck/run.sh [DIR...]     DIR: more AsciiDoc files to validate
set -euo pipefail

TCK_COMMIT=b2fcd096d085e261def3800f876b6dd82822a1b9
root=$(cd "$(dirname "$0")/../.." && pwd)
work=${TCK_WORK:-$(mktemp -d)}
echo "work directory: $work"

(cd "$root" && go build -o bin/galley ./cmd/galley)

if [ ! -d "$work/tck" ]; then
  git clone -q https://gitlab.eclipse.org/eclipse/asciidoc-lang/asciidoc-tck.git "$work/tck"
  git -C "$work/tck" checkout -q "$TCK_COMMIT"
  (cd "$work/tck" && npm ci --silent)
fi
if [ ! -d "$work/lang" ]; then
  git clone -q --depth 1 https://gitlab.eclipse.org/eclipse/asciidoc-lang/asciidoc-lang.git "$work/lang"
fi
(cd "$root/tools/tck" && npm ci --silent)

echo "== TCK"
(cd "$work/tck" && node harness/bin/asciidoc-tck.js cli --adapter-command "$root/bin/galley asg adapt")

echo "== ASG schema"
(cd "$root/tools/tck" && node validate.mjs --galley "$root/bin/galley" --schema "$work/lang/asg/schema.json" "$work/tck/tests" "$work/lang/docs" "$@")
