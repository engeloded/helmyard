package gitview

import (
	"context"
	"errors"
	"os/exec"
	"slices"
	"strings"
	"unicode/utf8"
)

// sinceBranch lists what differs from where the branch left the main one, with what is not committed.
func (r *Repository) sinceBranch(ctx context.Context, filters []setting) error {
	var unknown []File
	conflicts := map[string]bool{}
	for _, f := range r.Files {
		if f.Change == Untracked {
			unknown = append(unknown, f)
		}
		conflicts[f.Path] = f.Change == Conflict
	}
	r.Files = []File{}
	var err error
	if r.base, r.Base, err = branchBase(ctx, r.Root, r.Commit); err != nil || r.Base == "" {
		return err
	}
	raw, err := git(ctx, r.Root, filters, maxNames, append(diffArgs("--name-status"), "-z", r.base, "--")...)
	if err != nil && !errors.Is(err, ErrTooLarge) {
		return err
	}
	r.Truncated = r.Truncated || err != nil
	r.Files = append(r.Files, slices.Concat(parseNames(raw), unknown)...)
	for i, f := range r.Files {
		if conflicts[f.Path] {
			r.Files[i].Change = Conflict
		}
	}
	return nil
}

// branchBase is the commit where the branch left the main one, and the name of that, both "" when
// git knows none.
func branchBase(ctx context.Context, root, head string) (commit, name string, err error) {
	if head == "" {
		return "", "", nil
	}
	names := []string{"main", "master"}
	// It fails when the copy of origin does not know.
	raw, err := git(ctx, root, nil, maxStderr, "symbolic-ref", "--quiet", "refs/remotes/origin/HEAD")
	if err := unlessEnded(err); err != nil {
		return "", "", err
	}
	if ref, ok := strings.CutPrefix(strings.TrimSpace(string(raw)), "refs/remotes/origin/"); ok {
		names = append([]string{ref}, names...)
	}
	for _, name := range names {
		args := []string{"merge-base", "HEAD"}
		for _, ref := range []string{"refs/heads/" + name, "refs/remotes/origin/" + name} {
			raw, err := git(ctx, root, nil, maxStderr, "rev-parse", "--verify", "--quiet", "--end-of-options", ref+"^{commit}")
			if err := unlessEnded(err); err != nil {
				return "", "", err
			}
			if id := strings.TrimSpace(string(raw)); id != "" {
				args = append(args, id)
			}
		}
		if len(args) == 2 {
			continue
		}
		// Of the two copies the later one counts.
		raw, err := git(ctx, root, nil, maxStderr, args...)
		if err != nil {
			return "", "", unlessEnded(err) // the two have nothing in common
		}
		return strings.TrimSpace(string(raw)), name, nil
	}
	return "", "", nil
}

// unlessEnded leaves out that git ended with an error, which here means that there is no such thing.
func unlessEnded(err error) error {
	var ended *exec.ExitError
	if errors.As(err, &ended) {
		return nil
	}
	return err
}

// parseNames reads the output of git diff --name-status -z.
func parseNames(raw []byte) []File {
	var files []File
	seen := map[string]bool{}
	fields := strings.Split(string(raw), "\x00")
	fields = fields[:len(fields)-1] // empty, or cut off
	for i := 0; i+1 < len(fields); i += 2 {
		file := File{Path: fields[i+1], Change: Modified}
		switch fields[i][:min(len(fields[i]), 1)] {
		case "A":
			file.Change = Added
		case "D":
			file.Change = Deleted
		case "R":
			if i++; i+1 >= len(fields) {
				return files
			}
			file.From, file.Path, file.Change = file.Path, fields[i+1], Renamed
		}
		if seen[file.Path] || !utf8.ValidString(file.Path) || !utf8.ValidString(file.From) {
			continue // one with a conflict is there twice
		}
		seen[file.Path] = true
		files = append(files, file)
	}
	return files
}
