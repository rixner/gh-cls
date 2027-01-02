// Package gh is the GitHub API surface the tool depends on, expressed as domain
// operations rather than raw HTTP. It is built entirely on go-gh's public API;
// the Client interface is the seam that lets commands run against a fake in
// tests.
package gh

import "context"

// Client is the set of GitHub operations the commands use. It grows as
// commands need more endpoints. Commands depend on narrow subsets of it (see
// each command's own interface), so this full surface exists to document the
// implementation's contract and as the type New returns.
type Client interface {
	// OrgRole returns the authenticated user's membership role in org; "admin"
	// for owners. Used to guard org-mutating commands.
	OrgRole(ctx context.Context, org string) (string, error)

	// UserExists reports whether a GitHub account with the given login exists.
	// Used to validate roster usernames before any repository is created.
	UserExists(ctx context.Context, username string) (bool, error)

	// GetRepo fetches a repository. The bool is false (with a nil error) when
	// the repo does not exist.
	GetRepo(ctx context.Context, owner, name string) (*Repo, bool, error)
	// SetRepoTemplate marks a repository as a template repository.
	SetRepoTemplate(ctx context.Context, owner, name string) error
	// DeleteRepo deletes a repository.
	DeleteRepo(ctx context.Context, org, name string) error
	// ArchiveRepo archives a repository, making it read-only for everyone.
	ArchiveRepo(ctx context.Context, owner, name string) error
	// RenameRepo renames a repository.
	RenameRepo(ctx context.Context, owner, name, newName string) error

	// GetOrg reads current organization settings.
	GetOrg(ctx context.Context, org string) (*OrgSettings, error)
	// PatchOrg updates organization settings with the given fields.
	PatchOrg(ctx context.Context, org string, fields map[string]any) error
	// GetActionsPermissions reads the org-wide Actions policy.
	GetActionsPermissions(ctx context.Context, org string) (*ActionsPermissions, error)
	// SetActionsEnabledRepositories sets which repositories may run Actions org-wide.
	SetActionsEnabledRepositories(ctx context.Context, org, value string) error
	// CopilotSeatCount reports purchased Copilot seats; present is false on a
	// free org with no subscription.
	CopilotSeatCount(ctx context.Context, org string) (count int, present bool, err error)
	// GetTeam fetches a team by slug; the bool reports existence.
	GetTeam(ctx context.Context, org, slug string) (*Team, bool, error)
	// CreateTeam creates a closed team.
	CreateTeam(ctx context.Context, org, name string) (*Team, error)
	// AddTeamRepo grants a team the given permission on a repository.
	AddTeamRepo(ctx context.Context, org, teamSlug, owner, repo, permission string) error
	// TeamRepoPermission returns the permission a team holds on a repository, or
	// "" when it has no access.
	TeamRepoPermission(ctx context.Context, owner, repo, teamSlug string) (string, error)
	// ListTeamMembers returns the logins of a team's current members.
	ListTeamMembers(ctx context.Context, org, slug string) ([]string, error)
	// AddTeamMembership adds or invites a user to a team as a member, returning
	// the resulting state ("active" or "pending").
	AddTeamMembership(ctx context.Context, org, slug, username string) (string, error)
	// RemoveTeamMembership removes a user from a team.
	RemoveTeamMembership(ctx context.Context, org, slug, username string) error

	// ListBranchesWithCommitCount returns every branch with its exact commit count.
	ListBranchesWithCommitCount(ctx context.Context, owner, repo string) ([]BranchCount, error)
	// GenerateFromTemplate creates owner/name from a template repository.
	GenerateFromTemplate(ctx context.Context, tmplOwner, tmplRepo, owner, name string, private, includeAllBranches bool) error
	// AddCollaborator grants a user the given permission on a repository.
	AddCollaborator(ctx context.Context, owner, repo, username, permission string) error

	// ApplyRuleset applies the all-branches force-push/deletion-blocking ruleset.
	ApplyRuleset(ctx context.Context, org, repo string) error
	// GetRef returns the SHA a ref (e.g. "heads/main") points at.
	GetRef(ctx context.Context, owner, repo, ref string) (string, error)
	// CreateRef creates a fully-qualified ref (e.g. "refs/heads/feedback").
	CreateRef(ctx context.Context, owner, repo, ref, sha string) error
	// RebaseOntoEmptyRoot rebuilds branch's initial commit on top of a new empty
	// root commit (force-updating branch) and returns the root's SHA, the base the
	// feedback branch points at.
	RebaseOntoEmptyRoot(ctx context.Context, owner, repo, branch string) (string, error)
	// BranchExists reports whether a branch (short name) exists.
	BranchExists(ctx context.Context, owner, repo, branch string) (bool, error)
	// CreatePR opens a pull request.
	CreatePR(ctx context.Context, owner, repo, title, head, base, body string) error
	// PRExists reports whether the tool's pull request targeting base exists, in
	// any state.
	PRExists(ctx context.Context, owner, repo, base string) (bool, error)
	// FindPRByBase returns the number and state ("open"/"closed") of the tool's
	// pull request (any state) targeting base, identified by a head on the
	// repository's own default branch; found is false when none matches.
	FindPRByBase(ctx context.Context, owner, repo, base string) (number int, state string, found bool, err error)
	// EnableIssues turns on the Issues feature for a repository.
	EnableIssues(ctx context.Context, owner, repo string) error
	// CreateIssue opens an issue.
	CreateIssue(ctx context.Context, owner, repo, title, body string) error
	// IssueExists reports whether an issue (any state) with title exists.
	IssueExists(ctx context.Context, owner, repo, title string) (bool, error)
	// FindIssueByTitle returns the number and state ("open"/"closed") of an issue
	// (any state) with title, skipping pull requests; found is false when none matches.
	FindIssueByTitle(ctx context.Context, owner, repo, title string) (number int, state string, found bool, err error)
	// ListIssueComments returns every comment on an issue or pull request.
	ListIssueComments(ctx context.Context, owner, repo string, number int) ([]Comment, error)
	// AddComment posts a comment to an issue or pull request, returning its HTML URL.
	AddComment(ctx context.Context, owner, repo string, number int, body string) (htmlURL string, err error)

	// ListOrgReposByPrefix returns org repos whose name starts with prefix.
	ListOrgReposByPrefix(ctx context.Context, org, prefix string) ([]Repo, error)
	// ListDirectCollaborators returns a repo's direct collaborators.
	ListDirectCollaborators(ctx context.Context, owner, repo string) ([]Collaborator, error)
	// RemoveCollaborator removes a user's direct access to a repository.
	RemoveCollaborator(ctx context.Context, owner, repo, username string) error
	// ListRepoInvitations returns a repo's pending collaborator invitations.
	ListRepoInvitations(ctx context.Context, owner, repo string) ([]Invitation, error)
	// DeleteRepoInvitation cancels a repository invitation by ID.
	DeleteRepoInvitation(ctx context.Context, owner, repo string, id int64) error
	// UpdateRepoInvitation changes the access a pending invitation confers on
	// acceptance, using the invitation vocabulary (the Invitation* constants). The
	// bool is false when the invitation was already accepted or cancelled.
	UpdateRepoInvitation(ctx context.Context, owner, repo string, id int64, permission string) (bool, error)

	// GetPropertyDefinition fetches an org custom property's schema; the bool
	// reports existence.
	GetPropertyDefinition(ctx context.Context, org, name string) (*PropertyDefinition, bool, error)
	// SetPropertyDefinition creates or updates an org custom property's schema.
	SetPropertyDefinition(ctx context.Context, org string, def PropertyDefinition) error
	// ListRepoPropertyValues returns every repo's custom property values org-wide,
	// as repo name -> property name -> value, in one paginated listing.
	ListRepoPropertyValues(ctx context.Context, org string) (map[string]map[string]string, error)
	// GetRepoPropertyValues returns one repo's custom property values.
	GetRepoPropertyValues(ctx context.Context, org, repo string) (map[string]string, error)
	// SetRepoPropertyValue sets a single custom property on a repo, leaving the
	// repo's other property values untouched.
	SetRepoPropertyValue(ctx context.Context, org, repo, name, value string) error

	// ListRepoActivity returns a repo's recorded ref changes, newest first,
	// optionally restricted to one ref.
	ListRepoActivity(ctx context.Context, owner, repo, ref string) ([]Activity, error)
	// CommitExists reports whether a commit is still retrievable.
	CommitExists(ctx context.Context, owner, repo, sha string) (bool, error)
	// CompareCommits reports how head stands to base: "ahead" (head descends
	// from base), "behind" (head is an ancestor of base), "identical", or
	// "diverged" (neither, which means history was rewritten). found is false
	// when either commit is no longer on GitHub, which a force-push can cause.
	CompareCommits(ctx context.Context, owner, repo, base, head string) (status string, found bool, err error)
}

// Repo is the subset of a repository's fields the tool inspects.
type Repo struct {
	Name          string `json:"name"`
	Private       bool   `json:"private"`
	DefaultBranch string `json:"default_branch"`
	IsTemplate    bool   `json:"is_template"`
	HasIssues     bool   `json:"has_issues"`
	Archived      bool   `json:"archived"`
}

// restClient must satisfy Client.
var _ Client = (*restClient)(nil)
