package protocol

const MethodReviewCommits = "review/commits"

type CommitsResult struct {
	Commits []Commit `json:"commits"`
}

// Commit is one commit of a review, from the merge base to the head. Date is
// the committer date in strict ISO 8601.
type Commit struct {
	ID      string `json:"id"`
	Short   string `json:"short"`
	Subject string `json:"subject"`
	Author  string `json:"author"`
	Date    string `json:"date"`
	// Merge says it joins another branch, usually the base, into this one.
	Merge bool `json:"merge,omitempty"`
}
