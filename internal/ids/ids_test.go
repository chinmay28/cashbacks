package ids

import (
	"regexp"
	"sort"
	"testing"
)

func TestNew(t *testing.T) {
	shape := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	got := make([]string, 5000)
	seen := map[string]bool{}
	for i := range got {
		got[i] = New()
		if !shape.MatchString(got[i]) {
			t.Fatalf("%q is not a version 7 UUID", got[i])
		}
		if seen[got[i]] {
			t.Fatalf("%q made twice", got[i])
		}
		seen[got[i]] = true
	}
	if !sort.StringsAreSorted(got) {
		t.Error("ids do not sort in the order they were made")
	}
}
