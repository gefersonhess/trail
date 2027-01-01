package reviewing

import (
	"context"
	"slices"
	"strings"

	"github.com/gefersonhess/trail/internal/forge"
	"github.com/gefersonhess/trail/internal/logging"
	"github.com/gefersonhess/trail/internal/protocol"
	"github.com/gefersonhess/trail/internal/store"
)

// HasSince reports whether the server compared the review with a previous one.
func (r *Review) HasSince() bool {
	return r.Opened != nil && slices.ContainsFunc(r.Opened.Files, func(f protocol.File) bool { return f.Since != "" })
}

// QuietPush reports whether every push since the last review left the change
// as it was, such as one that merged the base.
func (r *Review) QuietPush() bool {
	return r.HasSince() && r.State.ReviewedHead != "" && r.State.ReviewedHead != r.Opened.Commits.Head &&
		!slices.ContainsFunc(r.Opened.Files, func(f protocol.File) bool { return NewSince(f.Since) })
}

// Untested are the names of the changed functions no test reaches.
func (r *Review) Untested() []string {
	out := []string{}
	for _, p := range r.PathList() {
		for _, id := range p.Untested {
			out = append(out, r.Short(id))
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// FailingChecks are the ones GitHub says failed, or else those trail watch
// stored.
func FailingChecks(pull *forge.PullRequest, stored *store.Pull) []forge.Check {
	if pull != nil && len(pull.FailingChecks) > 0 {
		return pull.FailingChecks
	}
	var out []forge.Check
	if stored != nil {
		for _, c := range stored.Failing {
			out = append(out, forge.Check{Name: c.Name, State: "FAILURE", URL: c.URL})
		}
	}
	return out
}

type (
	factsPart struct {
		Checks []checkPart `json:"checks"`
		// Reason is why the pull request is in the inbox, and Why what the
		// reviewer wrote about it.
		Reason   string   `json:"reason,omitempty"`
		Why      string   `json:"why,omitempty"`
		Untested []string `json:"untested"`
		// Quiet says that what was pushed since the last review changed nothing.
		Quiet        bool             `json:"quiet,omitempty"`
		API          []protocol.Entry `json:"api"`
		Dependencies []protocol.Entry `json:"dependencies"`
	}
	checkPart struct {
		Name string `json:"name"`
		URL  string `json:"url,omitempty"`
	}
)

// facts are what the reviewer should know before reading any code.
func (s *Session) facts() factsPart {
	v := s.shown
	out := factsPart{
		Checks: []checkPart{}, Why: s.state.Note, Untested: v.Untested(), Quiet: v.QuietPush(),
		API: []protocol.Entry{}, Dependencies: []protocol.Entry{},
	}
	for _, c := range FailingChecks(s.pull, s.stored) {
		out.Checks = append(out.Checks, checkPart{Name: c.Name, URL: c.URL})
	}
	if s.stored != nil {
		out.Reason = s.stored.Reason
	}
	for _, k := range v.projections.Kinds {
		switch k.Kind {
		case "api":
			out.API = append(out.API, k.Entries...)
		case "dependencies":
			out.Dependencies = append(out.Dependencies, k.Entries...)
		}
	}
	return out
}

// project finds what v does to the public API and the dependencies.
func (s *Session) project(ctx context.Context, v *version) {
	s.work(ctx, func(ctx context.Context) func(context.Context) {
		var out protocol.ProjectionsResult
		if err := s.conn.Call(ctx, protocol.MethodReviewProjections, map[string]any{"review": v.Opened.Review}, &out); err != nil {
			logging.From(ctx).Warn("review.projections", "error", err)
			return func(context.Context) {}
		}
		return func(context.Context) { v.projections = out }
	})
}

// why keeps the reviewer's own words on what they are here for.
func (s *Session) why(ctx context.Context, text string) (any, error) {
	return s.changeState(ctx, func(st *store.ReviewState) { st.Note = strings.TrimSpace(text) })
}
