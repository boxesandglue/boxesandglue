# Hyphenation patterns

Each language has two files here: `<tag>.txt`, the patterns, and `LICENSE-<tag>.md`, the licence of that set. They are the `hyph-*.pat.txt` files of the TeX [hyph-utf8](https://github.com/hyphenation/tex-hyphen) collection, unchanged. The tag is the lower-case BCP 47 tag, with `-`: `it`, `en-us`, `sr-cyrl`. A tag with a region falls back to its language (`en-AU` to `en`, `de-AT` to `de`).

galley does not embed them. A program names the directory, for example the one a release ships (`galley-patterns.tar.gz`):

```go
frontend.AddPatternDir("/usr/share/galley/patterns")
```

A language with no file in a named directory is set without hyphenation. Each set has its own author and licence, and the licences differ: read the `LICENSE-<tag>.md` of each set you ship. `licences/` has the full texts of the licences the notices name. Some sets are GPL, LGPL or MPL, and `ro` states no licence: leave out the files whose terms you cannot meet.

| Tag | Source set | Title | Copyright | Licence |
| :--- | :--- | :--- | :--- | :--- |
| [`bg`](../patterns/LICENSE-bg.md) | `hyph-bg` | Hyphenation patterns for Bulgarian | Copyright (C) 2000, 2004, 2017 Anton Zinoviev | see the notice |
| [`ca`](../patterns/LICENSE-ca.md) | `hyph-ca` | Hyphenation patterns for Catalan | Copyright (C) December 1991-January 1995, July 2003 Gonçal Badenes | LPPL |
| [`cs`](../patterns/LICENSE-cs.md) | `hyph-cs` | Hyphenation patterns for Czech | Copyright (C) 1995 Pavel Ševeček | GPL |
| [`cy`](../patterns/LICENSE-cy.md) | `hyph-cy` | Hyphenation patterns for Welsh | Copyright (C) 1996 Yannis Haralambous | LPPL, MIT |
| [`da`](../patterns/LICENSE-da.md) | `hyph-da` | Hyphenation patterns for Danish | Copyright (C) 1994 Frank Jensen | LPPL, MIT |
| [`de`](../patterns/LICENSE-de.md) | `hyph-de-1996` | German Hyphenation Patterns (Reformed Orthography, 2006) | Copyright (c) 2013-2024 | MIT, German, reformed spelling |
| [`el`](../patterns/LICENSE-el.md) | `hyph-el-monoton` | Hyphenation patterns for Modern Greek, monotonic | Copyright (C) 2008-2011 Dimitrios Filippou | LPPL, MIT |
| [`en`](../patterns/LICENSE-en.md) | `hyph-en-gb` | Hyphenation patterns for British English | Copyright (C) 1992, 1996, 2005, 2016 Dominik Wujastyk, Graham Toal | MIT |
| [`en-gb`](../patterns/LICENSE-en-gb.md) | `hyph-en-gb` | Hyphenation patterns for British English | Copyright (C) 1992, 1996, 2005, 2016 Dominik Wujastyk, Graham Toal | MIT |
| [`en-us`](../patterns/LICENSE-en-us.md) | `hyph-en-us` | Hyphenation patterns for American English | Copyright (C) 1990, 2004, 2005 Gerard D.C. Kuiken | see the notice |
| [`eo`](../patterns/LICENSE-eo.md) | `hyph-eo` | Hyphenation patterns for Esperanto | Copyright (C) 1999 Sergei B. Pokrovsky (Sergio Pokrovskij) | LPPL |
| [`es`](../patterns/LICENSE-es.md) | `hyph-es` | Hyphenation patterns for Spanish | Copyright (C) 1993, 1997 Javier Bezos, 2001-2019 Javier Bezos, CervanTeX | MIT/X11 |
| [`et`](../patterns/LICENSE-et.md) | `hyph-et` | Hyphenation patterns for Estonian | Copyright (C) 2004-2015 Enn Saar | MIT, LPPL |
| [`eu`](../patterns/LICENSE-eu.md) | `hyph-eu` | Hyphenation patterns for Basque | Copyright (C) 1997, 2008 Juan M. Aguirregabiria | see the notice |
| [`fi`](../patterns/LICENSE-fi.md) | `hyph-fi` | Hyphenation patterns for Finnish | Copyright (C) 1986, 1988, 1989 Kauko Saarinen | see the notice |
| [`fr`](../patterns/LICENSE-fr.md) | `hyph-fr` | Hyphenation patterns for French | Copyright (C) 1994-2002 Daniel Flipo, Bernard Gaulle, 2016 Arthur Reutenauer | MIT |
| [`ga`](../patterns/LICENSE-ga.md) | `hyph-ga` | Hyphenation patterns for Irish | Copyright (C) 2004-2015 Kevin P. Scannell | GPL, MIT |
| [`gl`](../patterns/LICENSE-gl.md) | `hyph-gl` | Hyphenation patterns for Galician | Copyright (C) 2006, 2007, 2008, 2010 Javier A. Múgica | Unlicence |
| [`grc`](../patterns/LICENSE-grc.md) | `hyph-grc` | Hyphenation patterns for Ancient Greek | Copyright (C) 2008-2016 Dimitrios Filippou | LPPL, MIT |
| [`gu`](../patterns/LICENSE-gu.md) | `hyph-gu` | Hyphenation patterns for Gujarati | Copyright (C) 2016 Santhosh Thottingal | MIT, LGPL, GPL |
| [`hi`](../patterns/LICENSE-hi.md) | `hyph-hi` | Hyphenation patterns for Hindi | Copyright (C) 2016 Santhosh Thottingal | MIT, LGPL, GPL |
| [`hr`](../patterns/LICENSE-hr.md) | `hyph-hr` | Hyphenation patterns for Croatian | Copyright (C) 1994, 1996, 2011, 2015 Igor Marinović | LPPL |
| [`hu`](../patterns/LICENSE-hu.md) | `hyph-hu` | Hyphenation patterns for Hungarian | Copyright (C) 2003 Bence Nagy | MPL, GPL, LGPL |
| [`hy`](../patterns/LICENSE-hy.md) | `hyph-hy` | Hyphenation patterns for Armenian | Copyright (C) 2010 Sahak Petrosyan | LGPL |
| [`id`](../patterns/LICENSE-id.md) | `hyph-id` | Hyphenation patterns for Bahasa Indonesia | Copyright (C) 1996, 1997 Jörg Knappen, Terry Mart | GPL |
| [`is`](../patterns/LICENSE-is.md) | `hyph-is` | Hyphenation patterns for Icelandic | Copyright (C) 1988, 2004 Jörgen Pind | LPPL |
| [`it`](../patterns/LICENSE-it.md) | `hyph-it` | Hyphenation patterns for Italian | Copyright (C) 2008-2011 Claudio Beccari | LPPL, MIT |
| [`kn`](../patterns/LICENSE-kn.md) | `hyph-kn` | Hyphenation patterns for Kannada | Copyright (C) 2016 Santhosh Thottingal | MIT, LGPL, GPL |
| [`ku`](../patterns/LICENSE-ku.md) | `hyph-kmr` | Hyphenation patterns for Kurmanji (Northern Kurdish) | Copyright (C) 2009 Jörg Knappen, Medeni Shemdê | LPPL |
| [`lt`](../patterns/LICENSE-lt.md) | `hyph-lt` | Hyphenation patterns for Lithuanian | Copyright (C) 1992 Sigitas Tolušis, Yannis Haralambous | MIT |
| [`lv`](../patterns/LICENSE-lv.md) | `hyph-lv` | Hyphenation patterns for Latvian | Copyright (C) 2004-2005 Janis Vilims | LGPL, GPL |
| [`ml`](../patterns/LICENSE-ml.md) | `hyph-ml` | Hyphenation patterns for Malayalam | Copyright (C) 2016 Santhosh Thottingal | MIT, LGPL, GPL |
| [`nb`](../patterns/LICENSE-nb.md) | `hyph-nb` | Hyphenation patterns for Norwegian, bokmål | Copyright (C) 2004–2005 Rune Kleveland, Ole Michael Selberg, 2007 Karl Ove Hufthammer | see the notice |
| [`nl`](../patterns/LICENSE-nl.md) | `hyph-nl` | Hyphenation patterns for Dutch | Copyright (C) 1996 Piet Tutelaers | MIT, Piet Tutelaers |
| [`nn`](../patterns/LICENSE-nn.md) | `hyph-nn` | Hyphenation patterns for Norwegian, nynorsk | Copyright (C) 2007 Karl Ove Hufthammer | see the notice |
| [`no`](../patterns/LICENSE-no.md) | `hyph-nb` | Hyphenation patterns for Norwegian, bokmål | Copyright (C) 2004–2005 Rune Kleveland, Ole Michael Selberg, 2007 Karl Ove Hufthammer | see the notice |
| [`pl`](../patterns/LICENSE-pl.md) | `hyph-pl` | Hyphenation patterns for Polish | Copyright (C) 1987-1995 Hanna Kołodziejska, Bogusław Jackowski, Marek Ryćko | MIT |
| [`pt`](../patterns/LICENSE-pt.md) | `hyph-pt` | Hyphenation patterns for Portuguese | Copyright (C) 1987, 1994, 1996, 2015 Pedro J. de Rezende, 1996, 2015 J. Joao Dias Almeida, 2024 Leonardo Araujo and Aline Benevides | BSD 3-clause licence |
| [`ro`](../patterns/LICENSE-ro.md) | `hyph-ro` | Hyphenation patterns for Romanian | Copyright (C) 1995-1996 Adrian Rezus | see the notice |
| [`ru`](../patterns/LICENSE-ru.md) | `hyph-ru` | Hyphenation patterns for Russian | Copyright (C) 1999-2003 Alexander I. Lebedev | LPPL |
| [`sk`](../patterns/LICENSE-sk.md) | `hyph-sk` | Hyphenation patterns for Slovak | Copyright (C) 1992 Jana Chlebíková | MIT |
| [`sl`](../patterns/LICENSE-sl.md) | `hyph-sl` | Hyphenation patterns for Slovenian | Copyright (C) 1990 Matjaž Vrečko | LPPL, MIT |
| [`sr-cyrl`](../patterns/LICENSE-sr-cyrl.md) | `hyph-sr-cyrl` | Hyphenation patterns for Serbian, Cyrillic script | Copyright (C) 1990-2003 Dejan Muhamedagić, Aleksandar Jelenak | GPL |
| [`sv`](../patterns/LICENSE-sv.md) | `hyph-sv` | Hyphenation patterns for Swedish | Copyright (C) 1994 Jan Michael Rynning | LPPL |
| [`tr`](../patterns/LICENSE-tr.md) | `hyph-tr` | Hyphenation patterns for Turkish | Copyright (C) 1987 Pierre A. MacKay, 2008, 2011 TUG | LPPL |
| [`uk`](../patterns/LICENSE-uk.md) | `hyph-uk` | Hyphenation patterns for Ukrainian | Copyright (C) 1998-2001 Maksym Polyakov | MIT, LPPL |
