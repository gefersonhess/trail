package protocol

const MethodReviewProjections = "review/projections"

// ProjectionsResult is each kind of projection with what the change does to
// it (ADR 0017).
type ProjectionsResult struct {
	Kinds []Projection `json:"kinds"`
}

// Projection is one kind: "api" or "dependencies".
type Projection struct {
	Kind    string  `json:"kind"`
	Entries []Entry `json:"entries"`
}

// Entry is one change of a kind: Change is added, removed or changed;
// Subject what changed, such as a function's or a module's name; Detail its
// signature or version at the head, and Before at the base.
type Entry struct {
	Change   string `json:"change"`
	Subject  string `json:"subject"`
	Detail   string `json:"detail,omitempty"`
	Before   string `json:"before,omitempty"`
	Breaking bool   `json:"breaking,omitempty"`
	Path     string `json:"path"`
	Line     int    `json:"line,omitempty"`
}
