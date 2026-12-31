package services

import (
	"renderer-service/constants"
)

// PageGeometry is the paper the document prints onto, in inches — the unit
// Chrome's print API speaks.
type PageGeometry struct {
	WidthInches  float64
	HeightInches float64
	MarginTop    float64
	MarginRight  float64
	MarginBottom float64
	MarginLeft   float64
}

// DefaultGeometry is A4 with one-inch margins.
func DefaultGeometry() PageGeometry {
	return PageGeometry{
		WidthInches:  constants.DefaultPageWidthInches,
		HeightInches: constants.DefaultPageHeightInches,
		MarginTop:    constants.DefaultMarginInches,
		MarginRight:  constants.DefaultMarginInches,
		MarginBottom: constants.DefaultMarginInches,
		MarginLeft:   constants.DefaultMarginInches,
	}
}

// namedSizes are the paper sizes a document may ask for by name, in inches.
var namedSizes = map[string][2]float64{
	"a3":      {11.69, 16.54},
	"a4":      {8.27, 11.69},
	"a5":      {5.83, 8.27},
	"letter":  {8.5, 11.0},
	"legal":   {8.5, 14.0},
	"tabloid": {11.0, 17.0},
}

// GeometryFrom reads page settings carried alongside the document.
//
// Every field is optional and every malformed value falls back to the default
// rather than failing the render. That asymmetry is deliberate: the settings
// originate in another system, whose exact schema this service does not own, and
// refusing to render a document because one key had an unexpected shape would
// block a signature ceremony over a cosmetic detail. Anything ignored is
// reported to the caller so the mismatch is visible rather than silent.
//
// Millimetres are assumed for numeric dimensions.
func GeometryFrom(settings map[string]any) (PageGeometry, []string) {
	geometry := DefaultGeometry()
	var ignored []string

	if len(settings) == 0 {
		return geometry, nil
	}

	if name, ok := firstString(settings, "pageSize", "page_size", "size", "format"); ok {
		if dimensions, known := namedSizes[normalizeName(name)]; known {
			geometry.WidthInches, geometry.HeightInches = dimensions[0], dimensions[1]
		} else {
			ignored = append(ignored, "unknown page size "+name)
		}
	}

	width, hasWidth := firstMillimetres(settings, "width", "pageWidth", "page_width")
	height, hasHeight := firstMillimetres(settings, "height", "pageHeight", "page_height")
	// Both or neither: half a page size is a misread of the schema, not an
	// instruction, and mixing one explicit dimension with one default would
	// silently distort the page.
	switch {
	case hasWidth && hasHeight:
		if inBounds(width, constants.MinPageInches, constants.MaxPageInches) &&
			inBounds(height, constants.MinPageInches, constants.MaxPageInches) {
			geometry.WidthInches, geometry.HeightInches = width, height
		} else {
			ignored = append(ignored, "page dimensions out of range")
		}
	case hasWidth != hasHeight:
		ignored = append(ignored, "only one page dimension given")
	}

	if landscape, ok := firstBool(settings, "landscape"); ok && landscape {
		geometry.WidthInches, geometry.HeightInches = geometry.HeightInches, geometry.WidthInches
	}

	applyMargins(settings, &geometry, &ignored)

	return geometry, ignored
}

func applyMargins(settings map[string]any, geometry *PageGeometry, ignored *[]string) {
	// A single scalar margin applies to all four edges.
	if margin, ok := firstMillimetres(settings, "margin", "margins"); ok {
		if inBounds(margin, 0, constants.MaxMarginInches) {
			geometry.MarginTop, geometry.MarginRight = margin, margin
			geometry.MarginBottom, geometry.MarginLeft = margin, margin
		} else {
			*ignored = append(*ignored, "margin out of range")
		}
		return
	}

	nested, ok := firstMap(settings, "margins", "margin", "pageMargins", "page_margins")
	if !ok {
		return
	}
	edges := []struct {
		keys   []string
		target *float64
	}{
		{[]string{"top"}, &geometry.MarginTop},
		{[]string{"right"}, &geometry.MarginRight},
		{[]string{"bottom"}, &geometry.MarginBottom},
		{[]string{"left"}, &geometry.MarginLeft},
	}
	for _, edge := range edges {
		value, present := firstMillimetres(nested, edge.keys...)
		if !present {
			continue
		}
		if !inBounds(value, 0, constants.MaxMarginInches) {
			*ignored = append(*ignored, edge.keys[0]+" margin out of range")
			continue
		}
		*edge.target = value
	}
}

func inBounds(value, low, high float64) bool { return value >= low && value <= high }

func normalizeName(name string) string {
	out := make([]rune, 0, len(name))
	for _, r := range name {
		switch {
		case r >= 'A' && r <= 'Z':
			out = append(out, r+('a'-'A'))
		case r == ' ' || r == '-' || r == '_':
		default:
			out = append(out, r)
		}
	}
	return string(out)
}

func firstString(settings map[string]any, keys ...string) (string, bool) {
	for _, key := range keys {
		if value, ok := settings[key].(string); ok && value != "" {
			return value, true
		}
	}
	return "", false
}

func firstBool(settings map[string]any, keys ...string) (bool, bool) {
	for _, key := range keys {
		if value, ok := settings[key].(bool); ok {
			return value, true
		}
	}
	return false, false
}

func firstMap(settings map[string]any, keys ...string) (map[string]any, bool) {
	for _, key := range keys {
		if value, ok := settings[key].(map[string]any); ok {
			return value, true
		}
	}
	return nil, false
}

// firstMillimetres reads a numeric setting and returns it in inches.
func firstMillimetres(settings map[string]any, keys ...string) (float64, bool) {
	for _, key := range keys {
		switch value := settings[key].(type) {
		case float64:
			return value / constants.MillimetersPerInch, true
		case int:
			return float64(value) / constants.MillimetersPerInch, true
		case int32:
			return float64(value) / constants.MillimetersPerInch, true
		case int64:
			return float64(value) / constants.MillimetersPerInch, true
		}
	}
	return 0, false
}
