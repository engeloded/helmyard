package harness

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/engeloded/sessionbay/internal/procfs"
)

// transcriptsBelow lists the transcripts in root that these processes write.
func transcriptsBelow(tree []procfs.Process, root string) ([]openTranscript, error) {
	var out []openTranscript
	for _, p := range tree {
		fds, err := os.ReadDir(fmt.Sprintf("/proc/%d/fd", p.PID))
		if err != nil {
			continue // it ended, or does not let itself be inspected
		}
		for _, fd := range fds {
			link := fmt.Sprintf("/proc/%d/fd/%s", p.PID, fd.Name())
			target, err := os.Readlink(link)
			if err != nil || !isTranscriptIn(root, target) {
				continue
			}
			if writes, err := writesTo(p.PID, fd.Name()); err != nil || !writes {
				continue // closed since it was listed, or another conversation's
			}
			out = append(out, openTranscript{path: target, file: link})
		}
	}
	return out, nil
}

// writesTo reports whether the descriptor was opened for writing.
func writesTo(pid int, fd string) (bool, error) {
	raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/fdinfo/%s", pid, fd))
	if err != nil {
		return false, err
	}
	for line := range strings.Lines(string(raw)) {
		value, ok := strings.CutPrefix(line, "flags:")
		if !ok {
			continue
		}
		flags, err := strconv.ParseUint(strings.TrimSpace(value), 8, 64)
		if err != nil {
			return false, fmt.Errorf("harness: descriptor flags: %w", err)
		}
		return flags&syscall.O_ACCMODE != syscall.O_RDONLY, nil
	}
	return false, errors.New("harness: descriptor without flags")
}

// WrittenBy are the files that these processes have open for writing, once for each process.
func WrittenBy(tree []procfs.Process) ([]OpenFile, error) {
	var files []OpenFile
	for _, p := range tree {
		files = append(files, writtenByOne(p.PID)...)
	}
	return files, nil
}

func writtenByOne(pid int) []OpenFile {
	fds, err := os.ReadDir(fmt.Sprintf("/proc/%d/fd", pid))
	if err != nil {
		return nil // it has ended
	}
	var files []OpenFile
	for _, fd := range fds {
		link := fmt.Sprintf("/proc/%d/fd/%s", pid, fd.Name())
		target, err := os.Readlink(link)
		target = strings.TrimSuffix(target, " (deleted)")
		if err != nil || !filepath.IsAbs(target) || slices.ContainsFunc(files, func(f OpenFile) bool { return f.Path == target }) {
			continue
		}
		if writable, err := writesTo(pid, fd.Name()); err == nil && writable {
			files = append(files, OpenFile{Path: target, Link: link})
		}
	}
	return files
}

// codexWriters looks through every process for transcripts that are being written.
func codexWriters() ([]writer, error) {
	links, err := filepath.Glob("/proc/[0-9]*/fd/*")
	if err != nil {
		return nil, err
	}
	var out []writer
	for _, link := range links {
		target, err := os.Readlink(link)
		if err != nil || !strings.HasSuffix(target, ".jsonl") || !strings.Contains(target, "/sessions/") {
			continue // also a process that ended, or that belongs to someone else
		}
		pid, err := strconv.Atoi(strings.Split(link, "/")[2])
		if err != nil {
			return nil, err
		}
		writes, err := writesTo(pid, filepath.Base(link))
		if err != nil && !procfs.Exited(err) {
			return nil, err
		}
		if writes {
			out = append(out, writer{target, pid})
		}
	}
	return out, nil
}
