package doctor_test

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/procfs"
)

// fakeAgent behaves as the name it was started by says: an agent that answers its prompt, or
// one with a fault that doctor has to find.
func fakeAgent(name string, args []string) error {
	after := func(option string) string {
		if i := slices.Index(args, option); i >= 0 && i+1 < len(args) {
			return args[i+1]
		}
		return ""
	}
	prompted := slices.Contains(args, "--")
	if slices.Equal(args, []string{"--version"}) {
		fmt.Println("0.0.1 (fake)")
		return nil
	}
	switch name {
	case "quits":
		return errors.New("cannot start")
	case "trust":
		fmt.Println("Do you trust the files in this folder?")
		key := os.Getenv("ANTHROPIC_API_KEY")
		fmt.Printf("Your key is %s, it ends in %s\n", key, key[max(0, len(key)-7):])
	case "codex":
		return fakeCodex(after("resume"), prompted)
	default:
		conversation := after("--resume") + after("--session-id")
		if name == "drop-session" && after("--session-id") != "" || name == "drop-resume" && after("--resume") != "" {
			conversation = uuid.NewString()
		}
		if err := fakeClaude(conversation, prompted); err != nil {
			return err
		}
	}
	for input := bufio.NewScanner(os.Stdin); input.Scan(); {
		if strings.TrimSpace(input.Text()) == "exit" {
			return nil
		}
	}
	// Not "select {}": where nothing else runs, Go takes that for a deadlock and ends the program.
	for {
		time.Sleep(time.Hour)
	}
}

func now() string { return time.Now().UTC().Format(time.RFC3339Nano) }

func fakeClaude(conversation string, prompted bool) error {
	dir := filepath.Join(os.Getenv("HOME"), ".claude")
	stat, err := procfs.ReadStat(os.Getpid())
	if err != nil {
		return err
	}
	if prompted {
		line := fmt.Sprintf(`{"type":"assistant","timestamp":%q,"message":{"stop_reason":"end_turn","content":[{"type":"text","text":"ready"}]}}`, now())
		if err := appendTo(filepath.Join(dir, "projects", "p", conversation+".jsonl"), line); err != nil {
			return err
		}
	}
	return appendTo(filepath.Join(dir, "sessions", fmt.Sprintf("%d.json", os.Getpid())),
		fmt.Sprintf(`{"sessionId":%q,"procStart":%q}`, conversation, harness.ClaudeStart(stat.Process)))
}

// fakeCodex keeps its transcript open, as Codex does.
func fakeCodex(conversation string, prompted bool) error {
	if conversation == "" {
		conversation = uuid.NewString()
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	path := filepath.Join(os.Getenv("HOME"), ".codex", "sessions", "2030", "01", "02", "rollout-x-"+conversation+".jsonl")
	if prompted {
		meta := fmt.Sprintf(`{"type":"session_meta","payload":{"id":%q,"cwd":%q,"originator":"codex-tui","source":"cli","thread_source":"user"}}`, conversation, cwd)
		done := fmt.Sprintf(`{"type":"event_msg","timestamp":%q,"payload":{"type":"task_complete","last_agent_message":"ready"}}`, now())
		if err := appendTo(path, meta+"\n"+done); err != nil {
			return err
		}
	}
	rollout, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	defer rollout.Close()
	time.Sleep(time.Hour)
	return nil
}

func appendTo(path, line string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(line + "\n")
	return errors.Join(err, f.Close())
}
