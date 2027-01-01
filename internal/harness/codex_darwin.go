package harness

import (
	"errors"
	"os"
	"strconv"
	"strings"

	"github.com/engeloded/sessionbay/internal/procfs"
)

const lsof = "/usr/sbin/lsof"

// openFiles lists what the processes have open. Those that ended are left out.
func openFiles(pids ...int) ([]openFile, error) {
	list := make([]string, len(pids))
	for i, pid := range pids {
		list[i] = strconv.Itoa(pid)
	}
	return listOpenFiles(lsof, "-p", strings.Join(list, ","))
}

// openFilesOf is openFiles, of no process too.
func openFilesOf(tree []procfs.Process) ([]openFile, error) {
	if len(tree) == 0 {
		return nil, nil
	}
	pids := make([]int, len(tree))
	for i, p := range tree {
		pids[i] = p.PID
	}
	return openFiles(pids...)
}

// WrittenBy are the files that these processes have open for writing, once for each process.
func WrittenBy(tree []procfs.Process) ([]OpenFile, error) {
	files, err := openFilesOf(tree)
	return writtenFiles(files), err
}

// StandardOutputs are the files that these processes have as their standard output or error.
func StandardOutputs(tree []procfs.Process) ([]StandardOutput, error) {
	files, err := openFilesOf(tree)
	return standardOutputs(files), err
}

// transcriptsBelow lists the transcripts in root that these processes write.
func transcriptsBelow(tree []procfs.Process, root string) ([]openTranscript, error) {
	files, err := openFilesOf(tree)
	if err != nil {
		return nil, err
	}
	var out []openTranscript
	for _, f := range files {
		if f.writes && isTranscriptIn(root, f.name) {
			out = append(out, openTranscript{path: f.name, file: f.name})
		}
	}
	return out, nil
}

// codexWriters looks through the user's processes for transcripts that are being written.
func codexWriters() ([]writer, error) {
	files, err := listOpenFiles(lsof, "-u", strconv.Itoa(os.Geteuid()))
	if err != nil {
		return nil, err
	}
	if len(files) == 0 { // not even this process
		return nil, errors.New("harness: lsof listed no open files")
	}
	var out []writer
	for _, f := range files {
		if f.writes && strings.HasSuffix(f.name, ".jsonl") && strings.Contains(f.name, "/sessions/") {
			out = append(out, writer{f.name, f.pid})
		}
	}
	return out, nil
}
