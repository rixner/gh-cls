package cmd

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/rixner/gh-cls/gh"
	"github.com/spf13/cobra"
)

// templateClient is the narrow set of GitHub operations template needs.
type templateClient interface {
	OrgRole(ctx context.Context, org string) (string, error)
	GetRepo(ctx context.Context, owner, name string) (*gh.Repo, bool, error)
	SetRepoTemplate(ctx context.Context, owner, name string) error
	GenerateFromTemplate(ctx context.Context, tmplOwner, tmplRepo, owner, name string, private, includeAllBranches bool) error
	BranchExists(ctx context.Context, owner, repo, branch string) (bool, error)
	ListBranchesWithCommitCount(ctx context.Context, owner, repo string) ([]gh.BranchCount, error)
	DeleteRepo(ctx context.Context, org, name string) error
	GetTeam(ctx context.Context, org, slug string) (*gh.Team, bool, error)
	AddTeamRepo(ctx context.Context, org, teamSlug, owner, repo, permission string) error
	TeamRepoPermission(ctx context.Context, owner, repo, teamSlug string) (string, error)
}

// templateOpts carries the resolved flags and dependencies for `gh cls template`.
type templateOpts struct {
	g           *globalOpts
	source      string
	allBranches bool
	markSource  bool
	staffRead   bool
	force       bool
	dryRun      bool
	newClient   func(context.Context) (templateClient, error)
	sleep       func(time.Duration)
}

func newTemplateCmd(g *globalOpts) *cobra.Command {
	o := &templateOpts{
		g:         g,
		newClient: func(context.Context) (templateClient, error) { return g.client() },
		sleep:     time.Sleep,
	}
	cmd := &cobra.Command{
		Use:   "template <repo>",
		Short: "Build a squashed, single-commit template repository",
		Long: `Create <repo> as a single-commit copy of a source repository, with none of
the source's history, and mark it a template repository so assign can generate
student repos from it. A bare <repo> is created in the configured org; pass
owner/name to create it elsewhere.

Only the source's default branch is copied unless -a/--all-branches is given,
which copies every branch, each as its own single commit. The branches of a
generated repo have unrelated histories, so they cannot be merged into one
another. Pass -a to assign as well, or student repos get only the default branch.

Only organization owners can see <repo> unless --staff-read, or
staff_read_templates: true in the config, gives the staff team read access to
it. The flag overrides the config, so --staff-read=false keeps one template from
the staff. The source's access is never changed.

This is an optional helper: assign clones whatever template an assignment names,
so any existing template repository works just as well. Generation runs purely
against the GitHub API: no local clone, no git binary, no separate credentials.`,
		Example: "  gh cls template hw1-template --source cs101-staff/hw1-dev\n" +
			"  gh cls template hw1-template --source cs101-staff/hw1-dev --all-branches",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !cmd.Flags().Changed("staff-read") {
				o.staffRead = g.cfg.StaffReadTemplates
			}
			return o.run(cmd.Context(), cmd.OutOrStdout(), args[0])
		},
	}
	f := cmd.Flags()
	f.StringVarP(&o.source, "source", "S", "", "source repo to squash (owner/name, required)")
	f.BoolVarP(&o.allBranches, "all-branches", "a", false, "include all source branches (default: default branch only)")
	f.BoolVar(&o.markSource, "mark-source", false, "mark the source a template repository if it is not already")
	f.BoolVar(&o.staffRead, "staff-read", false, "give the staff team read access to <repo> (default: the config's staff_read_templates)")
	f.BoolVarP(&o.force, "force", "F", false, "overwrite <repo> if it already exists")
	f.BoolVarP(&o.dryRun, "dry-run", "n", false, "describe what would be created without doing it")
	_ = cmd.MarkFlagRequired("source")
	return cmd
}

func (o *templateOpts) run(ctx context.Context, out io.Writer, repoArg string) error {
	// Output: the template repo to create. A bare name lands in the configured org.
	dstOwner, dstName, err := splitRepo(qualifyTemplate(repoArg, o.g.org))
	if err != nil {
		return err
	}
	dst := dstOwner + "/" + dstName

	// Source: the repo to squash. Always an explicit owner/name.
	srcOwner, srcName, err := splitRepo(o.source)
	if err != nil {
		return fmt.Errorf("--source: %w", err)
	}
	source := srcOwner + "/" + srcName

	// The --force delete below must never be able to destroy the source: if dst
	// and source name the same repository, deleting dst first would destroy the
	// very thing generation reads from.
	if strings.EqualFold(dstOwner, srcOwner) && strings.EqualFold(dstName, srcName) {
		return fmt.Errorf("destination %s is the same repository as --source %s; template would delete the source before rebuilding from it; pass a different repo name (the template is a separate repository generated from the source)", dst, source)
	}

	// A team can only be granted repositories its own org owns.
	if o.staffRead && !strings.EqualFold(dstOwner, o.g.org) {
		return fmt.Errorf("cannot give staff team %q read access to %s: the team belongs to %s and can only be granted repositories there; pass --staff-read=false to create the template without staff access", o.g.staffTeam, dst, o.g.org)
	}

	if o.dryRun {
		fmt.Fprintf(out, "DRY RUN: no changes will be made\n\n")
		fmt.Fprintf(out, "Would create %s from %s:\n", dst, source)
		if o.force {
			fmt.Fprintf(out, "  - overwrite %s if it already exists\n", dst)
		}
		if o.markSource {
			fmt.Fprintf(out, "  - mark %s a template repository if it is not already\n", source)
		}
		if o.allBranches {
			fmt.Fprintf(out, "  - generate a private %s from every branch of %s, each as a single commit (no source history)\n", dst, source)
		} else {
			fmt.Fprintf(out, "  - generate a private %s from %s as a single commit (no source history)\n", dst, source)
		}
		fmt.Fprintf(out, "  - mark %s a template repository\n", dst)
		if o.staffRead {
			fmt.Fprintf(out, "  - give staff team %q read access to %s\n", o.g.staffTeam, dst)
		}
		return nil
	}

	client, err := o.newClient(ctx)
	if err != nil {
		return err
	}
	if err := requireOwner(ctx, client, dstOwner); err != nil {
		return err
	}

	// The grant comes last, so a missing team must be caught before anything is
	// created or, with --force, deleted.
	if o.staffRead {
		if _, exists, err := client.GetTeam(ctx, dstOwner, o.g.staffTeam); err != nil {
			return fmt.Errorf("checking staff team %q: %w", o.g.staffTeam, err)
		} else if !exists {
			return fmt.Errorf("staff team %q not found in %s; run `gh cls setup` to create it", o.g.staffTeam, dstOwner)
		}
	}

	// Verify the source exists before anything destructive: with --force the
	// existing <repo> is deleted below, and it must never be destroyed only to
	// find the source it would be rebuilt from is gone.
	srcRepo, exists, err := client.GetRepo(ctx, srcOwner, srcName)
	if err != nil {
		return fmt.Errorf("reading source %s: %w", source, err)
	}
	if !exists {
		return fmt.Errorf("source %s not found", source)
	}

	// The source must have content to generate from.
	branch := srcRepo.DefaultBranch
	if branch == "" {
		return fmt.Errorf("source %s has no commits to generate from; add a commit first", source)
	}
	if ok, err := client.BranchExists(ctx, srcOwner, srcName, branch); err != nil {
		return fmt.Errorf("checking source %s for content: %w", source, err)
	} else if !ok {
		return fmt.Errorf("source %s has no commits on its default branch %q; add a commit first", source, branch)
	}

	// Record what --all-branches must copy, so the result can be checked against it.
	var branches []string
	if o.allBranches {
		srcBranches, err := client.ListBranchesWithCommitCount(ctx, srcOwner, srcName)
		if err != nil {
			return fmt.Errorf("listing branches of source %s: %w", source, err)
		}
		for _, b := range srcBranches {
			branches = append(branches, b.Name)
		}
	}

	// Generating from a repo requires it to be a template repository. We never
	// silently flip someone's source repo: it is a checked pre-condition, opted
	// into with --mark-source.
	if !srcRepo.IsTemplate {
		if !o.markSource {
			return fmt.Errorf("source %s is not a template repository; mark it in the GitHub UI, or re-run with --mark-source to set it", source)
		}
		if err := client.SetRepoTemplate(ctx, srcOwner, srcName); err != nil {
			return fmt.Errorf("marking source %s a template repository: %w", source, err)
		}
	}

	deletedExisting := false
	if _, exists, err := client.GetRepo(ctx, dstOwner, dstName); err != nil {
		return fmt.Errorf("checking for existing %s: %w", dst, err)
	} else if exists {
		if !o.force {
			return fmt.Errorf("%s already exists; pass -F/--force to overwrite", dst)
		}
		if err := client.DeleteRepo(ctx, dstOwner, dstName); err != nil {
			return fmt.Errorf("deleting existing %s: %w", dst, err)
		}
		deletedExisting = true
	}

	// Template generation copies the source's files as a single fresh commit on
	// its default branch (on every branch with --all-branches), exposing none of
	// the source's history.
	if err := client.GenerateFromTemplate(ctx, srcOwner, srcName, dstOwner, dstName, true, o.allBranches); err != nil {
		if deletedExisting {
			// The previous repo was already deleted for --force and could not be
			// rebuilt: there is now no template at all. Say so loudly.
			return fmt.Errorf("generating %s from %s failed AFTER the previous %s was deleted for --force: it is now gone and could not be rebuilt; fix the cause and re-run: %w", dst, source, dst, err)
		}
		return fmt.Errorf("generating %s from %s: %w", dst, source, err)
	}

	// From here the new repo exists. If finishing it fails, it is unusable (empty,
	// or not actually a template), so roll it back rather than leave a broken one.
	if err := o.finishTemplate(ctx, client, dstOwner, dstName, branches); err != nil {
		if delErr := client.DeleteRepo(ctx, dstOwner, dstName); delErr != nil {
			return fmt.Errorf("%w; additionally, rolling back %s failed; delete it manually before retrying: %v", err, dst, delErr)
		}
		return fmt.Errorf("%w (rolled back %s; re-run to try again)", err, dst)
	}

	if o.allBranches {
		fmt.Fprintf(out, "Created %s: %d branch(es) generated from %s, a single commit each (%s), marked a template repository.\n", dst, len(branches), source, strings.Join(branches, ", "))
	} else {
		fmt.Fprintf(out, "Created %s: single commit generated from %s, marked a template repository.\n", dst, source)
	}
	if o.staffRead {
		fmt.Fprintf(out, "Staff team %q has read access.\n", o.g.staffTeam)
	}
	return nil
}

// finishTemplate confirms a freshly generated repo is populated, marks it a
// template, and verifies that flag actually took. Each step is a post-condition
// assign depends on: it generates student repos from this template, which only
// works if the template has content and is itself marked a template repository.
// branches names the source branches the repo must carry beyond a populated
// default branch; it is empty unless --all-branches was given. Staff access, if
// wanted, is granted last, so staff are never given a template that failed a check.
func (o *templateOpts) finishTemplate(ctx context.Context, client templateClient, owner, name string, branches []string) error {
	// Generation is asynchronous: wait until the repo's default branch lands so
	// the template is not marked usable while still empty.
	if _, err := waitRepoReady(ctx, client, o.sleep, owner, name); err != nil {
		return err
	}
	if len(branches) > 0 {
		if err := o.waitBranches(ctx, client, owner, name, branches); err != nil {
			return err
		}
	}
	if err := client.SetRepoTemplate(ctx, owner, name); err != nil {
		return fmt.Errorf("marking %s/%s a template: %w", owner, name, err)
	}
	repo, exists, err := client.GetRepo(ctx, owner, name)
	if err != nil {
		return fmt.Errorf("verifying %s/%s: %w", owner, name, err)
	}
	if !exists {
		return fmt.Errorf("%s/%s disappeared right after it was created", owner, name)
	}
	if !repo.Private {
		return fmt.Errorf("%s/%s was created public but must be private (starter code must not be world-readable)", owner, name)
	}
	if !repo.IsTemplate {
		return fmt.Errorf("%s/%s was not marked a template repository (the change did not take effect)", owner, name)
	}
	if o.staffRead {
		return o.grantStaffRead(ctx, client, owner, name)
	}
	return nil
}

// grantStaffRead gives the staff team read access to owner/name and confirms the
// team holds it.
func (o *templateOpts) grantStaffRead(ctx context.Context, client templateClient, owner, name string) error {
	team := o.g.staffTeam
	if err := client.AddTeamRepo(ctx, owner, team, owner, name, "pull"); err != nil {
		return fmt.Errorf("granting staff team %q read on %s/%s: %w", team, owner, name, err)
	}
	perm, err := client.TeamRepoPermission(ctx, owner, name, team)
	if err != nil {
		return fmt.Errorf("verifying staff team %q access to %s/%s: %w", team, owner, name, err)
	}
	if perm != "pull" {
		return fmt.Errorf("staff team %q has permission %q on %s/%s after being granted read, want \"pull\" (the change did not take effect)", team, perm, owner, name)
	}
	return nil
}

// waitBranches polls until owner/name carries every branch in want, then verifies
// each is a single commit. The default branch landing says nothing about the
// others, and a branch that kept its history would expose the source's.
func (o *templateOpts) waitBranches(ctx context.Context, client templateClient, owner, name string, want []string) error {
	var missing []string
	for i := 0; i < readyAttempts; i++ {
		if i > 0 {
			o.sleep(readyDelay)
		}
		got, err := client.ListBranchesWithCommitCount(ctx, owner, name)
		if err != nil {
			return fmt.Errorf("verifying branches of %s/%s: %w", owner, name, err)
		}
		landed := make(map[string]bool, len(got))
		for _, b := range got {
			landed[b.Name] = true
		}
		missing = nil
		for _, b := range want {
			if !landed[b] {
				missing = append(missing, b)
			}
		}
		if len(missing) > 0 {
			continue
		}
		for _, b := range got {
			if b.Commits != 1 {
				return fmt.Errorf("branch %q of %s/%s was generated with %d commits, want a single commit (it would expose the source's history)", b.Name, owner, name, b.Commits)
			}
		}
		return nil
	}
	return fmt.Errorf("%s/%s is missing source branches after generation (%d attempts): %s", owner, name, readyAttempts, strings.Join(missing, ", "))
}
