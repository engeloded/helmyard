package gitview

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/engeloded/sessionbay/internal/guard"
)

const (
	// maxFiles is how many changed files are listed, and maxDiff how much of one's diff is given.
	maxFiles   = 300
	maxDiff    = 256 << 10
	maxCommits = 6
	// fresh is how long an answer stands, however many pages ask.
	fresh = 4 * time.Second
	// slowFresh is how long one stands that git took too long for: asking again costs as much.
	slowFresh = time.Minute
	// maxKept bounds the folders that are remembered.
	maxKept = 64
)

var (
	// ErrNoRepository means that the folder is not in a repository, or is gone.
	ErrNoRepository = errors.New("gitview: no repository")
	// ErrNotChanged means that the file is not among those that changed.
	ErrNotChanged = errors.New("gitview: the file has not changed")
)

// Since is what a repository is compared with.
type Since string

const (
	// SinceCommit is the last commit.
	SinceCommit Since = ""
	// SinceBranch is where the branch left the main one.
	SinceBranch Since = "branch"
)

// Repository is what changed in a repository since its last commit, or since its branch began.
type Repository struct {
	Root string `json:"root"`
	// Branch is "" when a commit is checked out and no branch.
	Branch string `json:"branch,omitempty"`
	Commit string `json:"commit,omitempty"`
	// Base is the branch that this one left. It is absent for SinceCommit, and when git knows no main
	// branch: then there are no files either.
	Base     string `json:"base,omitempty"`
	Upstream string `json:"upstream,omitempty"`
	// Ahead and Behind count commits against the upstream, as it was last fetched.
	Ahead   int      `json:"ahead"`
	Behind  int      `json:"behind"`
	Files   []File   `json:"files"`
	Added   int      `json:"added"`
	Removed int      `json:"removed"`
	Commits []Commit `json:"commits"`
	// Truncated says that more files changed than are listed, and More how many. More is 0 when they
	// are too many to be counted.
	Truncated bool `json:"truncated,omitempty"`
	More      int  `json:"more,omitempty"`
	// base is the commit, or the empty tree, that the files are compared with.
	base string
	// slow says that a part is missing because git took too long.
	slow bool
}

// Change is what became of a file.
type Change string

const (
	Added     Change = "added"
	Modified  Change = "modified"
	Deleted   Change = "deleted"
	Renamed   Change = "renamed"
	Untracked Change = "untracked"
	Conflict  Change = "conflict"
)

// File is one that changed.
type File struct {
	Path string `json:"path"`
	// From is the name it had before.
	From   string `json:"from,omitempty"`
	Change Change `json:"change"`
	// Staged says that all of the change is to be in the next commit.
	Staged bool `json:"staged,omitempty"`
	// Added and Removed count lines. Both are nil for a file with Secret or Why, and for one that was not
	// counted.
	Added   *int `json:"added,omitempty"`
	Removed *int `json:"removed,omitempty"`
	// Secret says that the file can hold a password or a key, by its name. Nothing of it is shown.
	Secret bool `json:"secret,omitempty"`
	// Why says why it has no diff.
	Why         Why `json:"why,omitempty"`
	modeChanged bool
}

// Why says why there is no diff of a file to show.
type Why string

const (
	WhyBinary     Why = "binary"
	WhyEmpty      Why = "empty"
	WhyMode       Why = "mode" // only its rights changed
	WhyName       Why = "name" // only its name changed
	WhyLarge      Why = "large"
	WhyRepository Why = "repository" // a folder with a git of its own
	WhyOther      Why = "other"      // no file, or one that cannot be read
)

// Commit is one of the last commits.
type Commit struct {
	ID      string    `json:"id"`
	Subject string    `json:"subject"`
	At      time.Time `json:"at"`
}

// Diff is how one file changed.
type Diff struct {
	Path string `json:"path"`
	Text string `json:"text"`
	// Cut says that there is more of it, and Why why there is no text to show.
	Cut bool `json:"cut,omitempty"`
	Why Why  `json:"why,omitempty"`
	// Secret says that the file can hold a password or a key, so that its text is not given.
	Secret bool `json:"secret,omitempty"`
}

// Viewer remembers what it read for a moment, and runs git for two folders at a time at most.
type Viewer struct {
	now  func() time.Time
	look func(ctx context.Context, folder string, since Since) (Repository, error)
	turn chan struct{}

	mu   sync.Mutex
	kept map[question]*kept
}

type question struct {
	folder string
	since  Since
}

// kept is an answer, or one that is on its way until done is closed.
type kept struct {
	done chan struct{}
	repo Repository
	err  error
	// until is zero while the answer is on its way. The Viewer's mu guards it.
	until time.Time
}

// New returns a Viewer.
func New() *Viewer {
	return &Viewer{now: time.Now, look: look, turn: make(chan struct{}, 2), kept: map[question]*kept{}}
}

// Look is the state of the folder's repository. Whoever asks while it is being read gets the same
// answer, and it is read to the end also when nobody waits any more, so that the next one has it.
func (v *Viewer) Look(ctx context.Context, folder string, since Since) (Repository, error) {
	one := v.answer(question{folder, since})
	select {
	case <-one.done:
		return one.repo, one.err
	case <-ctx.Done():
		return Repository{}, ctx.Err()
	}
}

func (v *Viewer) answer(asked question) *kept {
	v.mu.Lock()
	defer v.mu.Unlock()
	if one := v.kept[asked]; one != nil && (one.until.IsZero() || v.now().Before(one.until)) {
		return one
	}
	if len(v.kept) >= maxKept {
		maps.DeleteFunc(v.kept, func(_ question, one *kept) bool { return !one.until.IsZero() })
	}
	one := &kept{done: make(chan struct{})}
	v.kept[asked] = one
	go v.read(one, asked)
	return one
}

// Forget has the next Look read the folder again, also when the last answer still stands. One that is on
// its way stays.
func (v *Viewer) Forget(folder string, since Since) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if one := v.kept[question{folder, since}]; one != nil && !one.until.IsZero() {
		delete(v.kept, question{folder, since})
	}
}

func (v *Viewer) read(one *kept, asked question) {
	v.turn <- struct{}{}
	defer func() { <-v.turn }()
	one.err = guard.Do("reading a repository", func() (err error) {
		one.repo, err = v.look(context.Background(), asked.folder, asked.since)
		return err
	})
	stands := fresh
	if one.repo.slow || errors.Is(one.err, context.DeadlineExceeded) {
		stands = slowFresh
	}
	v.mu.Lock()
	one.until = v.now().Add(stands)
	v.mu.Unlock()
	close(one.done)
}

func (v *Viewer) wait(ctx context.Context) (func(), error) {
	select {
	case v.turn <- struct{}{}:
		return func() { <-v.turn }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Diff is how a file of the folder's repository changed. The path has to be one that Look lists, so
// that nothing else is ever read.
func (v *Viewer) Diff(ctx context.Context, folder string, since Since, path string) (Diff, error) {
	repo, err := v.Look(ctx, folder, since)
	if err != nil {
		return Diff{}, err
	}
	i := slices.IndexFunc(repo.Files, func(f File) bool { return f.Path == path })
	if i < 0 {
		return Diff{}, ErrNotChanged
	}
	if file := repo.Files[i]; file.Secret || file.Why != "" {
		return Diff{Path: path, Secret: file.Secret, Why: file.Why}, nil
	}
	release, err := v.wait(ctx)
	if err != nil {
		return Diff{}, err
	}
	defer release()
	file := repo.Files[i]
	if file.Change == Untracked {
		return whole(repo.Root, file.Path)
	}
	filters, err := harmless(ctx, repo.Root)
	if err != nil {
		return Diff{}, err
	}
	if secret, why, err := withheld(ctx, repo, file); err != nil || secret || why != "" {
		return Diff{Path: path, Secret: secret, Why: why}, err
	}
	// The name can also be that of a folder now, and what is in there was not asked for.
	args := append([]string{"--no-literal-pathspecs"}, diffArgs("--unified=3")...)
	args = append(args, repo.base, "--", ":(top,literal)"+file.Path, ":(top,exclude,literal)"+file.Path+"/")
	if file.From != "" {
		args = append(args, ":(top,literal)"+file.From, ":(top,exclude,literal)"+file.From+"/")
	}
	raw, err := git(ctx, repo.Root, filters, maxDiff, args...)
	if err != nil && !errors.Is(err, ErrTooLarge) {
		return Diff{}, err
	}
	out := Diff{Path: path, Cut: err != nil}
	// The names stand in the answer already.
	if at := bytes.Index(raw, []byte("\n@@")); at >= 0 {
		out.Text = text(raw[at+1:], out.Cut)
	} else if bytes.Contains(raw, []byte("\nBinary files ")) {
		out.Why = WhyBinary
	}
	return out, nil
}

// diffArgs starts a comparison that runs no program of the user's or the repository's.
func diffArgs(how string) []string {
	return []string{"diff", "--no-ext-diff", "--no-textconv", "--no-color", "--find-renames", "--ignore-submodules=dirty", "--submodule=short", how}
}

// baseOf is what the files are compared with: the last commit, or nothing before the first one.
func baseOf(ctx context.Context, root, commit string) (string, error) {
	if commit != "" {
		return "HEAD", nil
	}
	raw, err := git(ctx, root, nil, maxStderr, "hash-object", "-t", "tree", os.DevNull)
	return strings.TrimSpace(string(raw)), err
}

// text is raw as valid text, without the piece of a line at a cut.
func text(raw []byte, cut bool) string {
	if at := bytes.LastIndexByte(raw, '\n'); cut && at >= 0 {
		raw = raw[:at]
	}
	return strings.ToValidUTF8(strings.TrimSuffix(string(raw), "\n"), "\uFFFD")
}

func look(ctx context.Context, folder string, since Since) (Repository, error) {
	if info, err := os.Stat(folder); err != nil || !info.IsDir() {
		return Repository{}, ErrNoRepository
	}
	raw, err := git(ctx, folder, nil, maxStderr, "rev-parse", "--show-toplevel")
	if err != nil {
		var ended *exec.ExitError
		if errors.As(err, &ended) {
			return Repository{}, ErrNoRepository
		}
		return Repository{}, err
	}
	root := strings.TrimSuffix(string(raw), "\n")
	filters, err := harmless(ctx, root)
	if err != nil {
		return Repository{}, err
	}
	raw, err = git(ctx, root, filters, maxNames, "status", "--porcelain=v2", "--branch", "-z", "--untracked-files=all", "--ignore-submodules=dirty")
	if err != nil && !errors.Is(err, ErrTooLarge) {
		return Repository{}, err
	}
	repo := parseStatus(raw)
	repo.Root, repo.Truncated = root, err != nil
	repo.Commits = []Commit{}
	if since == SinceBranch {
		err = repo.sinceBranch(ctx, filters)
	} else {
		repo.base, err = baseOf(ctx, root, repo.Commit)
	}
	if err != nil {
		return Repository{}, err
	}
	repo.listOnce()
	if more := len(repo.Files) - maxFiles; more > 0 {
		if repo.Files = slices.Clone(repo.Files[:maxFiles]); !repo.Truncated {
			repo.More = more
		}
		repo.Truncated = true
	}
	repo.markSecrets()
	if since == SinceBranch && repo.Base == "" {
		return repo, nil
	}
	// Without the counts the list is still worth showing.
	if raw, err := git(ctx, root, filters, maxNames, append(diffArgs("--numstat"), "--raw", "-z", repo.base, "--")...); err == nil {
		repo.count(raw)
	} else {
		repo.slow = errors.Is(err, context.DeadlineExceeded)
	}
	repo.countUntracked()
	if repo.Commit != "" {
		raw, err := git(ctx, root, nil, maxOutput, "log", "-n", strconv.Itoa(maxCommits), "--no-show-signature", "--no-color", "--format=%h%x1f%ct%x1f%s", "-z", "HEAD", "--")
		if err != nil {
			return Repository{}, err
		}
		repo.Commits = parseCommits(raw)
	}
	return repo, nil
}

// parseStatus reads the second format of git status, whose records end with a zero byte.
func parseStatus(raw []byte) Repository {
	repo := Repository{Files: []File{}}
	records := strings.Split(string(raw), "\x00")
	// The last piece is empty, or a record that was cut off.
	records = records[:len(records)-1]
	for i := 0; i < len(records); i++ {
		kind, rest, _ := strings.Cut(records[i], " ")
		var file File
		switch kind {
		case "#":
			repo.head(rest)
			continue
		case "1":
			f := strings.SplitN(rest, " ", 8)
			if len(f) < 8 {
				continue
			}
			file = File{Path: f[7], Change: changeOf(f[0]), Staged: strings.HasSuffix(f[0], ".")}
		case "2":
			f := strings.SplitN(rest, " ", 9)
			if i++; len(f) < 9 || i >= len(records) {
				continue
			}
			file = File{Path: f[8], From: records[i], Change: Renamed, Staged: strings.HasSuffix(f[0], ".")}
		case "u":
			f := strings.SplitN(rest, " ", 10)
			if len(f) < 10 {
				continue
			}
			file = File{Path: f[9], Change: Conflict}
		case "?":
			file = File{Path: rest, Change: Untracked}
		default:
			continue
		}
		if !utf8.ValidString(file.Path) || !utf8.ValidString(file.From) {
			continue // it could not be asked for by this name
		}
		repo.Files = append(repo.Files, file)
	}
	return repo
}

// listOnce leaves out the untracked half of a file that only left the index: git lists it as deleted
// too, and it is that which has a diff.
func (r *Repository) listOnce() {
	known := map[string]bool{}
	for _, f := range r.Files {
		if f.Change != Untracked {
			known[f.Path] = true
		}
	}
	r.Files = slices.DeleteFunc(r.Files, func(f File) bool { return f.Change == Untracked && known[f.Path] })
}

func (r *Repository) head(line string) {
	key, value, _ := strings.Cut(line, " ")
	switch key {
	case "branch.oid":
		if value != "(initial)" {
			r.Commit = value[:min(len(value), 10)]
		}
	case "branch.head":
		if value != "(detached)" {
			r.Branch = value
		}
	case "branch.upstream":
		r.Upstream = value
	case "branch.ab":
		ahead, behind, _ := strings.Cut(value, " ")
		r.Ahead, _ = strconv.Atoi(strings.TrimPrefix(ahead, "+"))
		r.Behind, _ = strconv.Atoi(strings.TrimPrefix(behind, "-"))
	}
}

// changeOf reads the two letters of a file: what is staged, and what is not.
func changeOf(xy string) Change {
	switch {
	case strings.Contains(xy, "D"):
		return Deleted
	case strings.Contains(xy, "A"):
		return Added
	}
	return Modified
}

func parseCommits(raw []byte) []Commit {
	out := []Commit{}
	for record := range strings.SplitSeq(string(raw), "\x00") {
		f := strings.SplitN(record, "\x1f", 3)
		if len(f) < 3 {
			continue
		}
		seconds, err := strconv.ParseInt(f[1], 10, 64)
		if err != nil {
			continue
		}
		out = append(out, Commit{ID: f[0], Subject: strings.ToValidUTF8(f[2], "\uFFFD"), At: time.Unix(seconds, 0).UTC()})
	}
	return out
}
