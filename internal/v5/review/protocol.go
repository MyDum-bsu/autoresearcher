// Package review verifies externally signed evidence. It has no provider,
// signing, publication or network capability. The caller supplies the complete
// append-only history for one replayed subject and a trusted wall clock.
package review

import "encoding/json"

// Policy is frozen by the independent controller. Keys identify independent
// services for L1 and each critic's transport. Only the owner signs the last
// two roles. All byte strings are padded standard base64 in JSON.
type Policy struct {
	SchemaVersion int    `json:"schema_version"`
	L1            []byte `json:"l1"`
	Google        []byte `json:"google"`
	OpenAI        []byte `json:"openai"`
	Anthropic     []byte `json:"anthropic"`
	Owner         []byte `json:"owner"`
}

type Subject struct {
	Commit          string   `json:"commit"`
	Kind            string   `json:"kind"`
	PinSHA256       string   `json:"pin_sha256"`
	StatementSHA256 string   `json:"statement_sha256"`
	EvidenceSHA256  string   `json:"evidence_sha256"`
	CandidateSHA256 string   `json:"candidate_sha256"`
	ReplayedAt      string   `json:"replayed_at"`
	Authors         []string `json:"authors"`
}

type Receipt struct {
	Role      string `json:"role"`
	Payload   []byte `json:"payload"`
	Signature []byte `json:"signature"`
}

// Binding is flattened into each signed payload. ParentSHA256 names the raw
// policy for L1, the L1 manifest for each critic, the complete panel for the
// defense and the defended manifest for the attestation.
type Binding struct {
	SchemaVersion    int     `json:"schema_version"`
	Subject          Subject `json:"subject"`
	ManuscriptSHA256 string  `json:"manuscript_sha256"`
	ParentSHA256     string  `json:"parent_sha256"`
	IssuedAt         string  `json:"issued_at"`
	ExpiresAt        string  `json:"expires_at"`
}

type Check struct {
	CheckedAt    string `json:"checked_at"`
	ReportSHA256 string `json:"report_sha256"`
	Verified     bool   `json:"verified"`
}

// L1 signs the complete transitive author list, including adopted repairs,
// search and manuscript contributions. It also pins external check reports.
type L1 struct {
	Binding
	Authors            []string `json:"authors"`
	ProvenanceSHA256   string   `json:"provenance_sha256"`
	ProvenanceVerified bool     `json:"provenance_verified"`
	BlindBundleSHA256  string   `json:"blind_bundle_sha256"`
	ChecksSHA256       string   `json:"checks_sha256"`
	Independent        bool     `json:"independent"`
	CleanReplay        bool     `json:"clean_replay"`
	ControlsPassed     bool     `json:"controls_passed"`
	NoStubs            bool     `json:"no_stubs"`
	ObligationsMet     bool     `json:"obligations_met"`
	Novelty            Check    `json:"novelty"`
}

// Vote is signed by the trusted transport. Only the exact bytes in Report
// originate from a critic. The service binds the independent retrieval check
// and served model separately from the model's response.
type Vote struct {
	Binding
	Family            string          `json:"family"`
	Transport         string          `json:"transport"`
	AccountPlan       string          `json:"account_plan"`
	ServedModel       string          `json:"served_model"`
	Seat              string          `json:"seat"`
	Catalog           Check           `json:"catalog"`
	BlindBundleSHA256 string          `json:"blind_bundle_sha256"`
	RequestSHA256     string          `json:"request_sha256"`
	ResponseSHA256    string          `json:"response_sha256"`
	Blind             bool            `json:"blind"`
	Isolated          bool            `json:"isolated"`
	Independent       bool            `json:"independent"`
	GroundedSearch    bool            `json:"grounded_search"`
	Retrieval         Check           `json:"retrieval"`
	Report            json.RawMessage `json:"report"`
}

type Report struct {
	Verdict           string `json:"verdict"`
	Critique          string `json:"critique"`
	Attack            Attack `json:"attack"`
	PriorArt          string `json:"prior_art"`
	PDFSHA256         string `json:"pdf_sha256"`
	PhysicalPage      int    `json:"physical_page"`
	ReviewerObjection string `json:"reviewer_objection"`
	ChangeCondition   string `json:"change_condition"`
	Correctness       int    `json:"correctness"`
	Novelty           int    `json:"novelty"`
	Significance      int    `json:"significance"`
	Reproducibility   int    `json:"reproducibility"`
}

type Attack struct {
	Objection      string `json:"objection"`
	InstanceOrGap  string `json:"instance_or_gap"`
	Observation    string `json:"observation"`
	EvidenceSHA256 string `json:"evidence_sha256"`
	Disposition    string `json:"disposition"`
}

// Defense records the four scoped acknowledgments without a private transcript.
type Defense struct {
	Binding
	DurationMinutes      int  `json:"duration_minutes"`
	DerivedArgument      bool `json:"derived_argument"`
	ExplainedControl     bool `json:"explained_control"`
	ReproducedEvidence   bool `json:"reproduced_evidence"`
	IdentifiedLimitation bool `json:"identified_limitation"`
}

type Attestation struct {
	Binding
	Attest bool `json:"attest"`
}

type Decision struct {
	Status              string   `json:"status"`
	PublicationEligible bool     `json:"publication_eligible"`
	ManifestSHA256      string   `json:"manifest_sha256,omitempty"`
	ManuscriptSHA256    string   `json:"manuscript_sha256,omitempty"`
	Authors             []string `json:"authors"`
	EligibleFamilies    []string `json:"eligible_families"`
	AcceptedFamilies    []string `json:"accepted_families"`
	Vetoes              []string `json:"vetoes"`
	Reasons             []string `json:"reasons"`
}
