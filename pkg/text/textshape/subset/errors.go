package subset

import "errors"

var (
	// ErrNoTables is returned when building a font with no tables.
	ErrNoTables = errors.New("subset: no tables to build")

	// ErrMissingTable is returned when a required table is missing.
	ErrMissingTable = errors.New("subset: required table missing")

	// ErrInvalidGlyph is returned for invalid glyph references.
	ErrInvalidGlyph = errors.New("subset: invalid glyph reference")

	// errGlyfInstancing is returned when a glyph of a glyf font cannot be
	// instanced (malformed outline or variation data); HarfBuzz' subset
	// fails then.
	errGlyfInstancing = errors.New("subset: glyf: cannot instance a glyph")
	// errAvar2Instancing is returned when the avar2 data of a partial
	// instance cannot be read (normalize_axes_location fails).
	errAvar2Instancing = errors.New("subset: avar2: cannot instance the axis mappings")
)
