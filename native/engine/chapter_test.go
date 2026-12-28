package engine

import "testing"

func TestModuleChapterIDRoundTrip(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"ep-1-7722811541648591934", "ep-1-7722811541648591934"},
		{"v1_CoU1AhEcbUWJo1DVJMTFeWtlut8", "v1_CoU1AhEcbUWJo1DVJMTFeWtlut8"},
		{"raw:with:colon", "_b64_" + encodeRaw("raw:with:colon")},
		{"ep 1/2", "_b64_" + encodeRaw("ep 1/2")},
		{"_b64_literal", "_b64_" + encodeRaw("_b64_literal")},
	}
	for _, tc := range cases {
		id := moduleChapterID("hongguo", "7722809479158320153", tc.raw)
		wantID := "hongguo:7722809479158320153:" + tc.want
		if id != wantID {
			t.Fatalf("moduleChapterID(%q) = %q, want %q", tc.raw, id, wantID)
		}
		if got := moduleChapterRaw("hongguo", "7722809479158320153", id); got != tc.raw {
			t.Fatalf("moduleChapterRaw(%q) = %q, want %q", id, got, tc.raw)
		}
		prefix := "hongguo:7722809479158320153:"
		part := id[len(prefix):]
		if !cleanChapterPart.MatchString(part) {
			t.Fatalf("chapter part %q does not satisfy store key validation", part)
		}
	}
	if got := moduleChapterRaw("hongguo", "7722809479158320153", "ep-raw"); got != "ep-raw" {
		t.Fatalf("raw chapter ID changed: %q", got)
	}
}

func encodeRaw(raw string) string {
	id := moduleChapterID("s", "d", raw)
	const prefix = "s:d:_b64_"
	if len(id) < len(prefix) {
		panic("unexpected chapter ID " + id)
	}
	return id[len(prefix):]
}
