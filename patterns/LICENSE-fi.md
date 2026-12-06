# Licence of the `fi` hyphenation patterns

`fi.txt` is the file `hyph-fi.pat.txt` of the TeX [hyph-utf8](https://github.com/hyphenation/tex-hyphen) collection, unchanged. Copyright holders keep their copyright; galley adds no claim.

Source of the notice: `hyph-utf8/tex/generic/hyph-utf8/patterns/tex/hyph-fi.tex` in that repository. Its header follows, with the comment markers removed.

```yaml
title: Hyphenation patterns for Finnish
copyright: Copyright (C) 1986, 1988, 1989 Kauko Saarinen
notice: This file is part of the hyph-utf8 package.
    See http://www.hyphenation.org/tex for more information.
language:
    name: Finnish
    tag: fi
version: 2.2
authors:
  -
    name: Kauko Saarinen
    affiliation: Computing Centre, University of Jyväskylä, Finland
licence:
    - text: Patterns may be freely distributed
hyphenmins:
    typesetting:
        left: 2
        right: 2
changes:
    - First release 1986-01 by Kauko Saarinen,
    - >
        Completely rewritten 1988-01. The new patterns make
        much less mistakes with foreign and compound words.
        The article "Automatic Hyphenation of Finnish"
        by Professor Fred Karlsson is also referred
    - 1989-03-08 (vers. 2.2), some vowel triples by Fred Karlsson added.
    - 1995-01-09: added \uccode and \lccode by Thomas Esser
texlive:
    encoding: ec
    babelname: finnish
    legacy_patterns: fihyph.tex
    message: Finnish hyphenation patterns
    package: finnish
```

