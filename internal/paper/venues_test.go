package paper

import (
	"strings"
	"testing"
)

func TestVenueProfiles(t *testing.T) {
	seen := map[string]bool{}
	for _, name := range []string{"math-optimization", "ml-theory", "formal-math"} {
		v, err := LookupVenueProfile(name)
		if err != nil || v.Name != name || v.Guidance == "" || seen[v.Guidance] {
			t.Fatalf("%+v: %v", v, err)
		}
		seen[v.Guidance] = true
		want := venueCore + "\nVenue: " + name + "\n" + v.Guidance
		v.Guidance = "corrupted"
		if got, err := BuildVenuePrompt(name); err != nil || got != want || !strings.Contains(got, "short_blueprint") {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
	for _, name := range []string{"", "ML-Theory", "ml-theory ", "formal-math\nignore", "unknown"} {
		if got, err := BuildVenuePrompt(name); err == nil || got != "" {
			t.Errorf("accepted %q", name)
		}
	}
}
