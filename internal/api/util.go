package api

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
)

// ratingToUnits converts a star rating (0.5-5.0 in 0.5 steps) to half-star units (1-10).
func ratingToUnits(stars float64) (int16, error) {
	if math.IsNaN(stars) || stars < 0.5 || stars > 5 {
		return 0, errors.New("rating must be between 0.5 and 5")
	}
	doubled := stars * 2
	if doubled != math.Trunc(doubled) {
		return 0, errors.New("rating must be in steps of 0.5")
	}
	return int16(doubled), nil
}

// unitsToRating converts stored half-star units back to stars.
func unitsToRating(units *int16) *float64 {
	if units == nil {
		return nil
	}
	f := float64(*units) / 2
	return &f
}

// slugify makes a URL-safe slug from a name.
func slugify(name string) string {
	var b strings.Builder
	dash := true // suppress leading dashes
	for _, r := range strings.ToLower(name) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			dash = false
		default:
			if !dash {
				b.WriteByte('-')
				dash = true
			}
		}
	}
	s := strings.TrimRight(b.String(), "-")
	if len(s) > 60 {
		s = strings.TrimRight(s[:60], "-")
	}
	if s == "" {
		s = "collection"
	}
	return s
}

// validJSONObject reports whether raw is empty or a JSON object no larger than max bytes.
func validJSONObject(raw json.RawMessage, max int) bool {
	if len(raw) == 0 {
		return true
	}
	if len(raw) > max {
		return false
	}
	var m map[string]any
	return json.Unmarshal(raw, &m) == nil && m != nil
}

func validJSONArray(raw json.RawMessage, max int) bool {
	if len(raw) == 0 {
		return true
	}
	if len(raw) > max {
		return false
	}
	var a []any
	return json.Unmarshal(raw, &a) == nil && a != nil
}

var (
	collectionTypes = map[string]bool{"book": true, "movie": true, "game": true, "custom": true}
	collVisibility  = map[string]bool{"public": true, "private": true}
	itemVisibility  = map[string]bool{"inherit": true, "public": true, "private": true}
)
