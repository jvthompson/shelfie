package api

import (
	"encoding/json"
	"testing"
)

func TestRatingConversion(t *testing.T) {
	good := map[float64]int16{0.5: 1, 1: 2, 1.5: 3, 3: 6, 4.5: 9, 5: 10}
	for stars, want := range good {
		got, err := ratingToUnits(stars)
		if err != nil || got != want {
			t.Errorf("ratingToUnits(%v) = %v, %v; want %v", stars, got, err, want)
		}
		if back := unitsToRating(&got); *back != stars {
			t.Errorf("round trip %v -> %v", stars, *back)
		}
	}
	for _, bad := range []float64{0, 0.25, 0.9, 1.25, 2.7, 5.5, 6, -1} {
		if _, err := ratingToUnits(bad); err == nil {
			t.Errorf("ratingToUnits(%v) should fail", bad)
		}
	}
	if unitsToRating(nil) != nil {
		t.Error("nil units should map to nil rating")
	}
}

func TestSlugify(t *testing.T) {
	cases := map[string]string{
		"My Movies":               "my-movies",
		"  --Sci-Fi & Fantasy!! ": "sci-fi-fantasy",
		"!!!":                     "collection",
		"":                        "collection",
		"Ünïcode 2024":            "n-code-2024",
	}
	for in, want := range cases {
		if got := slugify(in); got != want {
			t.Errorf("slugify(%q) = %q; want %q", in, got, want)
		}
	}
}

func TestRawMessageNullDecodes(t *testing.T) {
	// The item PATCH handler relies on distinguishing an absent field from an
	// explicit null (clear the rating).
	var in struct {
		Rating json.RawMessage `json:"rating"`
	}
	if err := json.Unmarshal([]byte(`{"rating":null}`), &in); err != nil {
		t.Fatal(err)
	}
	if string(in.Rating) != "null" {
		t.Fatalf("explicit null should be kept as RawMessage, got %q", in.Rating)
	}
	var absent struct {
		Rating json.RawMessage `json:"rating"`
	}
	_ = json.Unmarshal([]byte(`{}`), &absent)
	if absent.Rating != nil {
		t.Fatal("absent field should stay nil")
	}
}
