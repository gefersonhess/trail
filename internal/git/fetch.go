package git

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// fetchNamespace is where Fetch stores the names it fetches, so they never
// collide with the repository's branches, remote-tracking refs or tags.
const fetchNamespace = "refs/trail/fetch/"

// tokenVariable carries a token to the credential helper of one git process,
// so it's never on a command line, which other users on the machine can see.
const tokenVariable = "TRAIL_GIT_TOKEN" //nolint:gosec // G101: the name of the variable that carries a token, not a token.

var (
	ErrUnknownRemote = errors.New("no such remote")
	ErrFetchFailed   = errors.New("fetch failed")

	errBadName = errors.New("not a name git can fetch")
)

// Credentials authenticate fetches over HTTPS to one host. The zero value
// leaves git's own credentials in charge.
type Credentials struct {
	// URL is the scheme and host the token is for, such as
	// https://github.com.
	URL   string
	Token string
}

// Fetch fetches revs from remote, with --no-tags, and returns the revision
// that now names each one locally. A full commit id is fetched as is and
// returned unchanged. Any other name, such as main or refs/pull/1/head, is
// stored under refs/trail/fetch/<remote>/ with a leading refs/ dropped, and
// that ref is returned. No branch, remote-tracking ref, tag or HEAD changes.
func (r *Repo) Fetch(ctx context.Context, remote string, revs []string, creds Credentials) ([]string, error) {
	remotes, err := run(ctx, r.root, "remote")
	if err != nil {
		return nil, fmt.Errorf("listing remotes: %w", err)
	}
	if !slices.Contains(strings.Split(strings.TrimSpace(string(remotes)), "\n"), remote) {
		return nil, ErrUnknownRemote
	}

	local := make([]string, len(revs))
	refspecs := make([]string, len(revs))
	for i, rev := range revs {
		if commitID(rev) {
			local[i], refspecs[i] = rev, rev
			continue
		}
		dst := fetchNamespace + remote + "/" + strings.TrimPrefix(rev, "refs/")
		if err := r.checkName(ctx, rev, dst); err != nil {
			return nil, fmt.Errorf("%w: %w", ErrFetchFailed, err)
		}
		local[i], refspecs[i] = dst, "+"+rev+":"+dst
	}

	// An empty --refmap stops git from also updating the remote-tracking refs
	// that the remote's configured refspec maps a fetched name to.
	args := []string{"fetch", "--quiet", "--no-tags", "--no-write-fetch-head", "--refmap=", "--end-of-options", remote}
	if creds.Token != "" {
		args = append(credentialArgs(creds.URL), args...)
	}
	cmd := command(ctx, r.root, append(args, refspecs...)...)
	if creds.Token != "" {
		cmd.Env = append(cmd.Env, tokenVariable+"="+creds.Token)
	}
	if err := runCommand(cmd); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrFetchFailed, err)
	}
	return local, nil
}

// credentialArgs replace every credential helper git would use with one that
// answers for url alone, with the token from tokenVariable. GitHub takes any
// username with a token as the password.
func credentialArgs(url string) []string {
	helper := `!f() { test "$1" = get || return 0; echo username=x-access-token; echo "password=$` + tokenVariable + `"; }; f`
	return []string{"-c", "credential.helper=", "-c", "credential." + url + ".helper=" + helper}
}

// checkName refuses a name that git would read as an option or a refspec, or
// that it couldn't store under dst.
func (r *Repo) checkName(ctx context.Context, rev, dst string) error {
	if rev == "" || strings.HasPrefix(rev, "-") || strings.HasPrefix(rev, "+") {
		return errBadName
	}
	if _, err := run(ctx, r.root, "check-ref-format", dst); err != nil {
		return errBadName
	}
	return nil
}

// commitID reports whether rev is a full SHA-1 or SHA-256 commit id.
func commitID(rev string) bool {
	if len(rev) != 40 && len(rev) != 64 {
		return false
	}
	for _, c := range rev {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}
