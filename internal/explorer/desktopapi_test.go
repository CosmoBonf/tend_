package explorer

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

// TestAFolderOfProjectsListsEachRepositoryWithItsBranch: a folder that is
// no repository, with an api on develop and a front on main, lists both,
// each with its own branch and changes. If it regresses, the window shows
// no branch for the owner's projects, every one of which is such a folder.
func TestAFolderOfProjectsListsEachRepositoryWithItsBranch(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("needs git")
	}
	root := t.TempDir()
	for _, name := range []string{"api", "front"} {
		dir := filepath.Join(root, name)
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		gitIn(t, dir, "init", "-q", "-b", "main")
		write(t, dir, "a.txt", "one\n")
		gitIn(t, dir, "add", "-A")
		gitIn(t, dir, "commit", "-q", "-m", "first")
	}
	gitIn(t, filepath.Join(root, "api"), "switch", "-q", "-c", "develop")
	write(t, filepath.Join(root, "front"), "a.txt", "two\n")

	got, repos := GitReposOf(root)
	if got != root || len(repos) != 2 {
		t.Fatalf("root %s, repos %+v", got, repos)
	}
	if repos[0].Name != "api" || repos[0].Branch != "develop" || repos[0].Changes != 0 {
		t.Errorf("api = %+v", repos[0])
	}
	if repos[1].Name != "front" || repos[1].Branch != "main" || repos[1].Changes != 1 {
		t.Errorf("front = %+v", repos[1])
	}

	// From inside one, it is that one alone.
	if _, inside := GitReposOf(filepath.Join(root, "api")); len(inside) != 1 || inside[0].Branch != "develop" {
		t.Errorf("inside the api: %+v", inside)
	}
}

// TestTheAccountInUseIsTheActiveOneGhNames: of the accounts gh knows for a
// host, the one marked active is the one shown, and the others are offered
// to switch to. If it regresses, the window names the wrong GitHub account
// for what pushing and the CI will use.
func TestTheAccountInUseIsTheActiveOneGhNames(t *testing.T) {
	out := `github.com
  ✓ Logged in to github.com account work-bot (keyring)
  - Active account: false
  - Git operations protocol: https
  ✓ Logged in to github.com account CosmoBonf (keyring)
  - Active account: true
  - Token scopes: 'repo'
`
	active, others := parseAuthStatus(out)
	if active != "CosmoBonf" || !slices.Equal(others, []string{"work-bot"}) {
		t.Fatalf("active %q, others %v", active, others)
	}
	if a, _ := parseAuthStatus("You are not logged into any GitHub hosts."); a != "" {
		t.Fatalf("not signed in, yet %q", a)
	}
}

// TestARemotesHostIsReadFromEitherKindOfURL: the account is asked of the
// host the origin is on, written as https or as scp-like ssh. If it
// regresses, a GitLab or GitHub Enterprise repository is asked of
// github.com.
func TestARemotesHostIsReadFromEitherKindOfURL(t *testing.T) {
	for url, want := range map[string]string{
		"https://github.com/CosmoBonf/tend_.git":  "github.com",
		"https://user:tok@gitlab.example.com/a/b": "gitlab.example.com",
		"git@github.com:CosmoBonf/tend_.git":      "github.com",
		"ssh://git@ghe.corp.example:2222/a/b.git": "ghe.corp.example",
		"/a/local/path": "",
	} {
		if got := remoteHost(url); got != want {
			t.Errorf("%s: %q, want %q", url, got, want)
		}
	}
}
