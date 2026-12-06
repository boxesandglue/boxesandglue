# tools/tck

Checks galley against the AsciiDoc Language (specification `.specs/galley-asg.md`):

- the TCK of the language, through the adapter `galley asg adapt`;
- the schema of the ASG, against the output of `galley document parse --format asg` for every AsciiDoc file in the directories given.

```
tools/tck/run.sh [DIR...]
```

It needs `git`, `node` and `npm`, and downloads the TCK (pinned to a commit) and the language repository. `validate.mjs` can be run alone: `node validate.mjs --galley ../../bin/galley --schema PATH/schema.json DIR...`.

The places where galley follows Asciidoctor, or differs, are in `docs/conformance.md`.
