package services

import (
	"math"
	"testing"
)

func closeTo(a, b float64) bool { return math.Abs(a-b) < 0.01 }

func TestGeometryDefaultsToA4(t *testing.T) {
	for _, settings := range []map[string]any{nil, {}} {
		geometry, ignored := GeometryFrom(settings)
		if !closeTo(geometry.WidthInches, 8.27) || !closeTo(geometry.HeightInches, 11.69) {
			t.Fatalf("expected A4, got %.2f x %.2f", geometry.WidthInches, geometry.HeightInches)
		}
		if len(ignored) != 0 {
			t.Fatalf("unexpected complaints for empty settings: %v", ignored)
		}
	}
}

func TestGeometryNamedSizes(t *testing.T) {
	cases := map[string][2]float64{
		"Letter":    {8.5, 11.0},
		"letter":    {8.5, 11.0},
		"LEGAL":     {8.5, 14.0},
		"A5":        {5.83, 8.27},
		"a 4":       {8.27, 11.69},
		"US-Letter": {0, 0}, // unknown, falls back
	}
	for name, want := range cases {
		geometry, ignored := GeometryFrom(map[string]any{"pageSize": name})
		if want[0] == 0 {
			if len(ignored) == 0 {
				t.Errorf("%s: an unknown size was accepted silently", name)
			}
			continue
		}
		if !closeTo(geometry.WidthInches, want[0]) || !closeTo(geometry.HeightInches, want[1]) {
			t.Errorf("%s: got %.2f x %.2f, want %.2f x %.2f",
				name, geometry.WidthInches, geometry.HeightInches, want[0], want[1])
		}
	}
}

func TestGeometryExplicitMillimetres(t *testing.T) {
	geometry, ignored := GeometryFrom(map[string]any{"width": 210.0, "height": 297.0})
	if !closeTo(geometry.WidthInches, 8.27) || !closeTo(geometry.HeightInches, 11.69) {
		t.Fatalf("210x297mm should be A4, got %.2f x %.2f", geometry.WidthInches, geometry.HeightInches)
	}
	if len(ignored) != 0 {
		t.Fatalf("unexpected complaints: %v", ignored)
	}
}

// Half a page size is a misread of the schema, not an instruction. Applying it
// would silently distort the page the signer agreed to.
func TestGeometryRefusesASingleDimension(t *testing.T) {
	geometry, ignored := GeometryFrom(map[string]any{"width": 210.0})
	if !closeTo(geometry.WidthInches, 8.27) {
		t.Fatal("a lone width was applied")
	}
	if len(ignored) == 0 {
		t.Fatal("a lone width was ignored without saying so")
	}
}

func TestGeometryRejectsOutOfRangeDimensions(t *testing.T) {
	for _, settings := range []map[string]any{
		{"width": 0.5, "height": 0.5},           // sub-inch
		{"width": 100000.0, "height": 100000.0}, // absurd
	} {
		geometry, ignored := GeometryFrom(settings)
		if !closeTo(geometry.WidthInches, 8.27) {
			t.Errorf("%v was applied", settings)
		}
		if len(ignored) == 0 {
			t.Errorf("%v was ignored silently", settings)
		}
	}
}

func TestGeometryLandscapeSwapsAxes(t *testing.T) {
	geometry, _ := GeometryFrom(map[string]any{"pageSize": "A4", "landscape": true})
	if !closeTo(geometry.WidthInches, 11.69) || !closeTo(geometry.HeightInches, 8.27) {
		t.Fatalf("landscape not applied: %.2f x %.2f", geometry.WidthInches, geometry.HeightInches)
	}
}

func TestGeometryMargins(t *testing.T) {
	scalar, _ := GeometryFrom(map[string]any{"margin": 10.0})
	if !closeTo(scalar.MarginTop, 0.3937) || !closeTo(scalar.MarginLeft, 0.3937) {
		t.Fatalf("scalar margin not applied: %+v", scalar)
	}

	nested, _ := GeometryFrom(map[string]any{
		"margins": map[string]any{"top": 50.8, "bottom": 50.8},
	})
	if !closeTo(nested.MarginTop, 2.0) || !closeTo(nested.MarginBottom, 2.0) {
		t.Fatalf("nested margins not applied: %+v", nested)
	}
	// Unspecified edges keep the default rather than collapsing to zero.
	if !closeTo(nested.MarginLeft, 1.0) {
		t.Fatalf("unspecified margin did not keep its default: %+v", nested)
	}
}

// The settings come from a system this service does not own, so an unexpected
// shape must degrade to defaults instead of failing a signing ceremony.
func TestGeometryToleratesUnexpectedShapes(t *testing.T) {
	geometry, _ := GeometryFrom(map[string]any{
		"pageSize": 42,
		"width":    "210mm",
		"margins":  "wide",
		"unknown":  map[string]any{"nested": true},
	})
	if !closeTo(geometry.WidthInches, 8.27) || !closeTo(geometry.MarginTop, 1.0) {
		t.Fatalf("malformed settings changed the page: %+v", geometry)
	}
}
