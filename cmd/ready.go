package cmd

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/rixner/gh-cls/gh"
)

// How long to wait for an asynchronously-generated repo to become ready.
const (
	readyAttempts = 10
	readyDelay    = 2 * time.Second
)

// repoReady is the client slice needed to confirm a generated repository is
// usable: that it exists and its default branch has actually landed.
type repoReady interface {
	GetRepo(ctx context.Context, owner, name string) (*gh.Repo, bool, error)
	BranchExists(ctx context.Context, owner, repo, branch string) (bool, error)
}

// waitRepoReady polls until owner/repo exists with a populated default branch,
// returning the repo. Repository generation from a template is asynchronous, so
// the repo object can appear before its starter commit lands; confirming the
// default branch resolves means later steps act on real content rather than an
// empty shell, whether that is creating a feedback ref on a student repo or
// generating student repos from a freshly built template.
func waitRepoReady(ctx context.Context, c repoReady, sleep func(time.Duration), owner, repo string) (*gh.Repo, error) {
	// Generation is never instant. Across real runs the immediate check failed
	// every time and the next one succeeded, so looking first only ever spent a
	// repository read and a ref read to be told what was already known.
	sleep(readyDelay)
	for i := 0; i < readyAttempts; i++ {
		// A real API error (auth, permissions, a 5xx that outlived its retries) is
		// surfaced immediately rather than swallowed: polling through it would hide
		// the actual cause behind a generic "did not become ready" timeout. Only a
		// not-yet-populated repo (no error, just no default branch) keeps polling.
		r, exists, err := c.GetRepo(ctx, owner, repo)
		if err != nil {
			return nil, fmt.Errorf("waiting for %s/%s to become ready: %w", owner, repo, err)
		}
		if exists && r.DefaultBranch != "" {
			ok, err := c.BranchExists(ctx, owner, repo, r.DefaultBranch)
			if err != nil {
				return nil, fmt.Errorf("waiting for %s/%s to become ready: %w", owner, repo, err)
			}
			if ok {
				return r, nil
			}
		}
		sleep(readyDelay)
	}
	return nil, fmt.Errorf("repository %s/%s did not become ready after generation (no populated default branch after %d attempts)", owner, repo, readyAttempts)
}

// waitBranches polls until owner/repo carries every named branch. waitRepoReady
// vouches only for the default branch, which says nothing about the others.
func waitBranches(ctx context.Context, c repoReady, sleep func(time.Duration), owner, repo string, branches []string) error {
	missing := branches
	for i := 0; i < readyAttempts && len(missing) > 0; i++ {
		if i > 0 {
			sleep(readyDelay)
		}
		var absent []string
		for _, b := range missing {
			ok, err := c.BranchExists(ctx, owner, repo, b)
			if err != nil {
				return fmt.Errorf("checking for branch %q on %s/%s: %w", b, owner, repo, err)
			}
			if !ok {
				absent = append(absent, b)
			}
		}
		missing = absent
	}
	if len(missing) > 0 {
		return fmt.Errorf("%s/%s is missing template branches after generation (%d attempts): %s", owner, repo, readyAttempts, strings.Join(missing, ", "))
	}
	return nil
}
