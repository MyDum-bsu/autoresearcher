package paper

import "fmt"

// Strings returned by value keep venue-specific guidance from mutating the
// common contract or leaking into the next review.
type VenueProfile struct {
	Name     string
	Guidance string
}

const venueCore = `Choose full_proof, sketch_plus_appendix or short_blueprint from the verified proof profile and the venue's needs. Explain where the argument's difficulty lies; do not infer it from line counts.
Preserve all hypotheses, quantifiers, constants and scope. Map every formal statement to a verified Lean declaration. Distinguish mathematical claims from bibliographic mentions and support claims with exact source pages. Never assert novelty or significance without evidence.`

func LookupVenueProfile(name string) (VenueProfile, error) {
	switch name {
	case "math-optimization":
		return VenueProfile{name, "Explain the optimization model, feasibility and sharpness. Expose the central inequality, boundary cases and independently checked numerical comparisons."}, nil
	case "ml-theory":
		return VenueProfile{name, "Specify the learning setting, distributional assumptions and probability guarantees. Compare rates, constants and computational costs under matched assumptions."}, nil
	case "formal-math":
		return VenueProfile{name, "Explain the formalization choices, statement correspondence, reusable lemmas and dependency structure. Distinguish kernel verification from mathematical interpretation."}, nil
	default:
		return VenueProfile{}, fmt.Errorf("unknown venue profile %q", name)
	}
}

func BuildVenuePrompt(name string) (string, error) {
	v, err := LookupVenueProfile(name)
	if err != nil {
		return "", err
	}
	return venueCore + "\nVenue: " + v.Name + "\n" + v.Guidance, nil
}
