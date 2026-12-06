# Licence of the `eo` hyphenation patterns

`eo.txt` is the file `hyph-eo.pat.txt` of the TeX [hyph-utf8](https://github.com/hyphenation/tex-hyphen) collection, unchanged. Copyright holders keep their copyright; galley adds no claim.

Source of the notice: `hyph-utf8/tex/generic/hyph-utf8/patterns/tex/hyph-eo.tex` in that repository. Its header follows, with the comment markers removed.

```yaml
title: Hyphenation patterns for Esperanto
copyright: Copyright (C) 1999 Sergei B. Pokrovsky (Sergio Pokrovskij)
notice: This file is part of the hyph-utf8 package.
    See http://www.hyphenation.org/tex for more information.
language:
    name: Esperanto
    tag: eo
version: 1.0 1999-08-10
authors:
  -
    name: Sergei B. Pokrovsky
    contact: pok (at) iis.nsk.su
licence:
    name: LPPL
    version: 1
    or_later: true
    url: https://latex-project.org/lppl/
changes:
    - 1999-07-25  0.0  First try with the hyphenation patterns by Paul Peeraerts
    - 1999-08-10  1.0  Complete redesign of the patterns by S.B. Pokrovsky
hyphenmins:
    typesetting:
        left: 2
        right: 2
texlive:
    encoding: il3
    babelname: esperanto
    legacy_patterns: eohyph.tex
    message: Esperanto hyphenation patterns
    description: |-
        Hyphenation patterns for Esperanto ISO Latin 3 and UTF-8 encodings.
        Note that TeX distributions don't ship any suitable fonts in Latin 3
        encoding, so unless you create your own font support or want to use
        MlTeX, using native Unicode engines is highly recommended.
==========================================
More documentation can be found near the end of this file.
```

The full text of the licences the notice names, as published by their authors:

- [`licences/LPPL-1.3c.txt`](licences/LPPL-1.3c.txt)
