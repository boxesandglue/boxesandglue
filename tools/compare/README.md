# tools/compare

Compares the block structure galley reads with the one Asciidoctor.js (the reference) reads, over any directories of AsciiDoc files.

```sh
make                       # builds bin/galley
cd tools/compare && npm install
node compare.mjs --galley ../../bin/galley --out report.md DIR...
```

The report gives, per directory, how many files have the same tree of blocks, the first difference by kind, and the titles and paragraph texts that differ. It is a measure of progress, not a test: some documents use Antora includes or extensions that neither side can resolve.
