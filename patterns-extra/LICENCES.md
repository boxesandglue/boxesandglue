# Hyphenation patterns that are distributed as separate files

These sets of the TeX [hyph-utf8](https://github.com/hyphenation/tex-hyphen)
collection are not under a permissive licence, or state none, so galley does
not embed them in the library. They are plain data files, shipped next to the
program (the release has them as `galley-patterns-extra`), and read at run
time when the program names the directory:

```go
frontend.AddPatternDir("/usr/share/galley/patterns-extra")
```

A program that does not name it hyphenates these languages with no patterns
(the other 39 are built in). Each file is the unchanged `hyph-*.pat.txt` of its
set, under the licence stated below; the texts of the licences are in
`licences/`. Copyright holders keep their copyright; galley adds no claim.

| File | Language tag | Source set | Title | Copyright | Licence |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `cs.txt` | `cs` | `hyph-cs` | Hyphenation patterns for Czech | Copyright (C) 1995 Pavel Ševeček | GPL |
| `hu.txt` | `hu` | `hyph-hu` | Hyphenation patterns for Hungarian | Copyright (C) 2003 Bence Nagy | MPL, GPL, LGPL |
| `hy.txt` | `hy` | `hyph-hy` | Hyphenation patterns for Armenian | Copyright (C) 2010 Sahak Petrosyan | LGPL |
| `id.txt` | `id` | `hyph-id` | Hyphenation patterns for Bahasa Indonesia | Copyright (C) 1996, 1997 Jörg Knappen, Terry Mart | GPL |
| `lv.txt` | `lv` | `hyph-lv` | Hyphenation patterns for Latvian | Copyright (C) 2004-2005 Janis Vilims | LGPL, GPL |
| `ro.txt` | `ro` | `hyph-ro` | Hyphenation patterns for Romanian | Copyright (C) 1995-1996 Adrian Rezus | none stated: the source says "[None]"; to be clarified with the maintainers |
| `sc.txt` | `sc` | `hyph-sr-cyrl` | Hyphenation patterns for Serbian, Cyrillic script | Copyright (C) 1990-2003 Dejan Muhamedagić, Aleksandar Jelenak | GPL |

Notes:

- GPL: Czech (version 2 or later), Indonesian (version 2), Serbian Cyrillic
  (no version stated). LGPL: Armenian (3.0). Latvian: LGPL 2.1 or GPL 2 or
  later, at the user's option. Hungarian: MPL 1.1, GPL 2.0 or LGPL 2.1, at the
  user's option.
- Romanian states no licence ("[None]" in the source). It stays here until the
  maintainers are asked and answer.
- Licence texts: `licences/GPL-2.0.txt`, `GPL-3.0.txt`, `LGPL-2.1.txt`,
  `LGPL-3.0.txt`, `MPL-1.1.txt`, as published by the GNU project and Mozilla.
