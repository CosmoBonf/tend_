package explorer

import (
	"errors"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// What tend desktop's window asks of git and of GitHub Actions, through its
// bridge: the files panel's own work (git.go, ci.go, history.go), answered
// as values instead of drawn, so the window's Git and CI views say what the
// panel says, by the same code.

// GitView is a repository's state as the window's Git view lists it.
type GitView struct {
	Top      string       `json:"top"`
	Branch   string       `json:"branch"`
	Upstream string       `json:"upstream,omitempty"`
	Ahead    int          `json:"ahead"`
	Behind   int          `json:"behind"`
	Changes  []GitChanged `json:"changes"`
}

// GitChanged is one change: its path from the top, git's two letters, and
// which of staged, changed or untracked it is.
type GitChanged struct {
	Path     string `json:"path"`
	Orig     string `json:"orig,omitempty"`
	Index    string `json:"index"`
	Work     string `json:"work"`
	Staged   bool   `json:"staged"`
	Unstaged bool   `json:"unstaged"`
	New      bool   `json:"untracked"`
	Conflict bool   `json:"conflict"`
}

// DesktopGit is the repository dir is in, with its state.
func DesktopGit(dir string) (Git, *Status, error) {
	g := FindRepo(dir)
	if g.Top == "" {
		return g, nil, ErrNoRepo
	}
	st, err := g.Status()
	return g, st, err
}

// GitViewOf is the state of the repository dir is in.
func GitViewOf(dir string) (GitView, error) {
	g, st, err := DesktopGit(dir)
	if err != nil {
		return GitView{}, err
	}
	v := GitView{Top: g.Top, Branch: st.Branch, Upstream: st.Upstream, Ahead: st.Ahead, Behind: st.Behind, Changes: []GitChanged{}}
	for _, c := range st.Changes {
		v.Changes = append(v.Changes, GitChanged{
			Path: c.Path, Orig: c.Orig, Index: string(c.Index), Work: string(c.Work),
			Staged: c.Staged(), Unstaged: c.Unstaged() && !c.Untracked(), New: c.Untracked(), Conflict: c.Conflicted(),
		})
	}
	return v, nil
}

// GitChange is the change at a path, for a diff, a discard.
func GitChange(st *Status, path string) (Change, error) {
	if c, ok := st.Of(path); ok {
		return c, nil
	}
	return Change{}, errors.New("nothing changed at " + path)
}

// GitLogEntry is one commit, stash or tag of a list.
type GitLogEntry struct {
	Ref     string `json:"ref"`
	Subject string `json:"subject"`
	Meta    string `json:"meta"`
}

// GitHistory is the recent commits, or those of a path.
func GitHistory(g Git, path string) ([]GitLogEntry, error) {
	list, err := g.Log(path)
	if err != nil {
		return nil, err
	}
	out := make([]GitLogEntry, 0, len(list))
	for _, e := range list {
		out = append(out, GitLogEntry{Ref: e.ref, Subject: e.subject, Meta: e.meta})
	}
	return out, nil
}

// GitShowCommit is a commit's change, as the panel's history shows one.
func GitShowCommit(g Git, ref string) (string, error) {
	return g.Show(histCommits, ref, "")
}

// CIView is the branch's runs on GitHub Actions, as the panel's CI view has
// them: its repository and branch, and the runs, newest first.
type CIView struct {
	Slug   string  `json:"slug"`
	Branch string  `json:"branch"`
	Head   string  `json:"head"`
	Runs   []CIRun `json:"runs"`
}

// errNoGh is what the CI says with no GitHub CLI: it is what reads GitHub.
var errNoGh = errors.New("gh, the GitHub CLI, is not installed: the CI is read through it")

func ghBinary() (string, error) {
	gh, err := exec.LookPath("gh")
	if err != nil {
		return "", errNoGh
	}
	return gh, nil
}

// CIOf is the runs of the branch dir is on, shared with the panels as
// ciRunsShared keeps them: the window asking is one more panel, not
// another fifteen calls a minute.
func CIOf(dir string) (CIView, error) {
	g, st, err := DesktopGit(dir)
	if err != nil {
		return CIView{}, err
	}
	gh, err := ghBinary()
	if err != nil {
		return CIView{}, err
	}
	slug := ciSlug(g, st)
	if slug == "" {
		return CIView{}, errors.New("this repository is not on GitHub")
	}
	runs, err := ciRunsShared(gh, slug, st.Branch)
	if runs == nil {
		runs = []CIRun{}
	}
	return CIView{Slug: slug, Branch: st.Branch, Head: st.Head, Runs: runs}, err
}

// CIJobsOf is a run's jobs, with their steps.
func CIJobsOf(slug string, run int64) ([]CIJob, error) {
	gh, err := ghBinary()
	if err != nil {
		return nil, err
	}
	return ciJobs(gh, slug, run)
}

// CIRerun runs a run again: what failed in it, or all of it.
func CIRerun(slug string, run int64, failed bool) error {
	gh, err := ghBinary()
	if err != nil {
		return err
	}
	args := []string{"run", "rerun", strconv.FormatInt(run, 10), "-R", slug}
	if failed {
		args = append(args, "--failed")
	}
	_, err = ciGh(gh, args...)
	return err
}

// CILog is a job's log, cleaned of GitHub's times, and the line of its
// first error.
func CILog(slug string, job int64) (string, int, error) {
	gh, err := ghBinary()
	if err != nil {
		return "", 0, err
	}
	out, err := ciGh(gh, "api", "repos/"+slug+"/actions/jobs/"+strconv.FormatInt(job, 10)+"/logs")
	if err != nil {
		return "", 0, err
	}
	text, line := cleanCILog(out)
	return text, line, nil
}

// GitRepo is one repository of the folder a space is about: where it is,
// its name from that folder, and its state.
type GitRepo struct {
	Top      string `json:"top"`
	Name     string `json:"name"`
	Branch   string `json:"branch"`
	Upstream string `json:"upstream,omitempty"`
	Ahead    int    `json:"ahead"`
	Behind   int    `json:"behind"`
	Changes  int    `json:"changes"`
	Error    string `json:"error,omitempty"`
}

// GitReposOf is the repositories the files panel shows for dir (reposFor):
// the one dir is in, or — for a folder of projects, the owner's deliMT
// with its api and front side by side, which is no repository itself —
// each one under it. The window found no git in such a folder at all,
// and so showed no branch, before it asked this.
func GitReposOf(dir string) (root string, out []GitRepo) {
	root, repos := reposFor(dir)
	out = []GitRepo{}
	for _, g := range repos {
		r := GitRepo{Top: g.Top, Name: filepath.Base(g.Top)}
		if rel, err := filepath.Rel(root, g.Top); err == nil && rel != "." {
			r.Name = rel
		}
		st, err := g.Status()
		if err != nil {
			r.Error = err.Error()
		} else {
			r.Branch, r.Upstream, r.Ahead, r.Behind, r.Changes = st.Branch, st.Upstream, st.Ahead, st.Behind, len(st.Changes)
		}
		out = append(out, r)
	}
	return root, out
}

// GitAccount is who a repository's work goes out as: the name and email
// git signs commits with there, and the account the GitHub CLI is signed
// in to for the host its origin is on — what pushing, the CI and the
// issues use.
type GitAccount struct {
	Name  string `json:"name,omitempty"`
	Email string `json:"email,omitempty"`
	Host  string `json:"host,omitempty"`
	Login string `json:"login,omitempty"`
	// Others are the host's other accounts gh knows, for `gh auth switch`.
	Others []string `json:"others,omitempty"`
	// Problem says why there is no login: no gh, not signed in.
	Problem string `json:"problem,omitempty"`
}

func GitAccountOf(dir string) GitAccount {
	var a GitAccount
	cfg := func(key string) string {
		out, _ := exec.Command("git", "-C", dir, "config", "--get", key).Output()
		return strings.TrimSpace(string(out))
	}
	a.Name, a.Email = cfg("user.name"), cfg("user.email")
	a.Host = "github.com"
	if url, err := exec.Command("git", "-C", dir, "remote", "get-url", "origin").Output(); err == nil {
		if h := remoteHost(strings.TrimSpace(string(url))); h != "" {
			a.Host = h
		}
	}
	gh, err := ghBinary()
	if err != nil {
		a.Problem = err.Error()
		return a
	}
	// gh writes its status to stderr, and exits non-zero when any account
	// it knows has a problem; what it says is read either way.
	out, _ := exec.Command(gh, "auth", "status", "--hostname", a.Host).CombinedOutput()
	a.Login, a.Others = parseAuthStatus(string(out))
	if a.Login == "" {
		a.Problem = "the GitHub CLI is not signed in to " + a.Host + " — run `gh auth login`"
	}
	return a
}

// parseAuthStatus reads gh auth status: each "account NAME" line, and the
// one followed by "Active account: true" is the one in use.
func parseAuthStatus(s string) (active string, others []string) {
	var last string
	for _, line := range strings.Split(s, "\n") {
		if i := strings.Index(line, " account "); i >= 0 && strings.Contains(line, "Logged in to") {
			f := strings.Fields(line[i+len(" account "):])
			if len(f) > 0 {
				last = f[0]
				others = append(others, last)
			}
			continue
		}
		if strings.Contains(line, "Active account: true") && last != "" {
			active = last
		}
	}
	if active == "" && len(others) == 1 {
		active = others[0]
	}
	kept := others[:0]
	for _, o := range others {
		if o != active {
			kept = append(kept, o)
		}
	}
	return active, kept
}

// remoteHost is the host of a remote's URL, https or scp-like.
func remoteHost(url string) string {
	if i := strings.Index(url, "://"); i >= 0 {
		rest := url[i+3:]
		if at := strings.LastIndex(strings.SplitN(rest, "/", 2)[0], "@"); at >= 0 {
			rest = rest[at+1:]
		}
		host := strings.SplitN(rest, "/", 2)[0]
		return strings.SplitN(host, ":", 2)[0]
	}
	if at := strings.Index(url, "@"); at >= 0 {
		if c := strings.Index(url[at:], ":"); c >= 0 {
			return url[at+1 : at+c]
		}
	}
	return ""
}
