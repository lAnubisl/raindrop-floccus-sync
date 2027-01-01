package clients

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"raindrop-floccus-sync/internal/interfaces"
	"raindrop-floccus-sync/internal/models"
)

const (
	giteaOriginMain = "origin/main"
	gitRevParse     = "rev-parse"
	bookmarksFile   = "bookmarks.xbel"
	syncStateFile   = ".raindrop-sync/state.json"
)

type GiteaSshGitClient struct {
	Configuration models.Configuration
	Runner        interfaces.ICommandRunner
	SSH           interfaces.IGitSshEnvironmentProvider
	initialized   bool
	environment   map[string]string
}

func (g *GiteaSshGitClient) run(ctx context.Context, dir string, args ...string) (models.CommandResult, error) {
	bounded, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	return g.Runner.Run(bounded, "git", args, dir, g.environment)
}
func (g *GiteaSshGitClient) git(ctx context.Context, args ...string) (string, error) {
	result, err := g.run(ctx, g.Configuration.WorkingDirectory, args...)
	if err != nil {
		return "", err
	}
	if result.ExitCode != 0 {
		return "", &models.Failure{Message: "Git operation failed.", Transient: true}
	}
	return strings.TrimSpace(result.Output), nil
}
func (g *GiteaSshGitClient) Initialize(ctx context.Context) error {
	if g.initialized {
		return nil
	}
	var err error
	g.environment, err = g.SSH.Environment()
	if err != nil {
		return err
	}
	dir := g.Configuration.WorkingDirectory
	if info, err := os.Lstat(filepath.Join(dir, ".git")); os.IsNotExist(err) {
		entries, readErr := os.ReadDir(dir)
		if readErr != nil && !os.IsNotExist(readErr) {
			return models.Recovery("Cannot inspect Git working directory.")
		}
		if len(entries) > 0 {
			return models.Recovery("Git working directory is nonempty and is not a repository.")
		}
		if err = os.MkdirAll(filepath.Dir(dir), 0700); err != nil {
			return fmt.Errorf("cannot create repository parent")
		}
		result, err := g.run(ctx, "", "clone", "--branch", "main", "--single-branch", "--origin", "origin", "--", g.Configuration.RepositoryURL, dir)
		if err != nil {
			return err
		}
		if result.ExitCode != 0 {
			return &models.Failure{Message: "Git clone failed.", Transient: true}
		}
	} else if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return models.Recovery("The Git metadata path is not a regular directory.")
	}
	remote, err := g.git(ctx, "remote", "get-url", "origin")
	if err != nil {
		return err
	}
	if remote != g.Configuration.RepositoryURL {
		return models.Recovery("The working repository has a different origin.")
	}
	branch, err := g.git(ctx, "branch", "--show-current")
	if err != nil {
		return err
	}
	if branch != "main" {
		return models.Recovery("The working repository must be on main.")
	}
	if _, err = g.git(ctx, "config", "--local", "user.name", g.Configuration.AuthorName); err != nil {
		return err
	}
	if _, err = g.git(ctx, "config", "--local", "user.email", g.Configuration.AuthorEmail); err != nil {
		return err
	}
	g.initialized = true
	return nil
}
func (g *GiteaSshGitClient) fetch(ctx context.Context) error {
	_, err := g.git(ctx, "fetch", "--prune", "origin", "+refs/heads/main:refs/remotes/origin/main")
	return err
}
func (g *GiteaSshGitClient) Refresh(ctx context.Context) (bool, error) {
	if err := g.fetch(ctx); err != nil {
		return false, err
	}
	result, err := g.run(ctx, g.Configuration.WorkingDirectory, "merge", "--ff-only", giteaOriginMain)
	if err != nil {
		return false, err
	}
	if result.ExitCode == 0 {
		return true, nil
	}
	return false, nil
}
func (g *GiteaSshGitClient) Revision(ctx context.Context) (string, error) {
	return g.git(ctx, gitRevParse, "HEAD")
}
func (g *GiteaSshGitClient) Commit(ctx context.Context) error {
	if _, err := g.git(ctx, "add", "--", bookmarksFile, syncStateFile); err != nil {
		return err
	}
	result, err := g.run(ctx, g.Configuration.WorkingDirectory, "diff", "--cached", "--quiet", "--exit-code", "--", bookmarksFile, syncStateFile)
	if err != nil {
		return err
	}
	if result.ExitCode == 0 {
		return nil
	}
	if result.ExitCode != 1 {
		return &models.Failure{Message: "Cannot inspect staged synchronization changes.", Transient: true}
	}
	_, err = g.git(ctx, "commit", "--only", "-m", "Synchronize Raindrop and Floccus bookmarks", "--", bookmarksFile, syncStateFile)
	return err
}
func (g *GiteaSshGitClient) Push(ctx context.Context, base string) (bool, error) {
	// A single synchronization commit must descend from the leased revision.
	revision, err := g.Revision(ctx)
	if err != nil {
		return false, err
	}
	if revision != base {
		ok, err := g.IsSynchronizationCommit(ctx, base)
		if err != nil {
			return false, err
		}
		if !ok {
			return false, models.Recovery("Refusing to push an unrecognized local history.")
		}
	}
	result, err := g.run(ctx, g.Configuration.WorkingDirectory, "push", "--porcelain", "--force-with-lease=refs/heads/main:"+base, "origin", "main:main")
	if err != nil {
		return false, err
	}
	if result.ExitCode == 0 {
		return true, nil
	}
	if err = g.fetch(ctx); err != nil {
		return false, err
	}
	remote, err := g.git(ctx, gitRevParse, giteaOriginMain)
	if err != nil {
		return false, err
	}
	if remote != base {
		return false, nil
	}
	return false, &models.Failure{Message: "Git push failed.", Transient: true}
}
func (g *GiteaSshGitClient) IsSynchronizationCommit(ctx context.Context, base string) (bool, error) {
	parent, err := g.git(ctx, gitRevParse, "HEAD^")
	if err != nil {
		return false, err
	}
	if parent != base {
		return false, nil
	}
	changed, err := g.git(ctx, "diff-tree", "--no-commit-id", "--name-only", "-r", "HEAD")
	if err != nil {
		return false, err
	}
	return onlySynchronizationFiles(changed), nil
}
func onlySynchronizationFiles(changed string) bool {
	if changed == "" {
		return false
	}
	for _, name := range strings.Split(changed, "\n") {
		if name != bookmarksFile && name != syncStateFile {
			return false
		}
	}
	return true
}
func (g *GiteaSshGitClient) RestoreRemote(ctx context.Context, base string) error {
	if err := g.fetch(ctx); err != nil {
		return err
	}
	remote, err := g.git(ctx, gitRevParse, giteaOriginMain)
	if err != nil {
		return err
	}
	if remote == base {
		return models.Recovery("Git remote did not advance after a rejected synchronization push.")
	}
	status, err := g.git(ctx, "status", "--porcelain")
	if err != nil {
		return err
	}
	if status != "" {
		return models.Recovery("The working tree has pending changes; refusing to restore remote history.")
	}
	revision, err := g.Revision(ctx)
	if err != nil {
		return err
	}
	if revision != base {
		ok, err := g.IsSynchronizationCommit(ctx, base)
		if err != nil {
			return err
		}
		if !ok {
			return models.Recovery("Local commits cannot be safely reconciled.")
		}
		if _, err = g.git(ctx, "update-ref", "refs/raindrop-sync/rejected/"+revision, revision); err != nil {
			return err
		}
		_, err = g.git(ctx, "reset", "--merge", giteaOriginMain)
		return err
	}
	_, err = g.git(ctx, "merge", "--ff-only", giteaOriginMain)
	return err
}
