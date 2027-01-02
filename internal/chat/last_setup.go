package chat

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
	"time"

	runtime "github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/transcript"
)

// LastSetup is what an agent had last of what can be changed while it runs, as far as its
// conversation tells. What is not known is empty.
type LastSetup struct {
	// Mode is the permission mode in plain words, without the plan that Codex can make within one.
	Mode string
	// ModeUnsure says that the mode can be from before File.Started: nothing around it has a time.
	ModeUnsure bool
	Effort     string
	// ModelID is the model of Codex, which writes down what it is set to.
	ModelID string
	// Chosen is the model that the user chose in Claude, nil for none. Claude can answer with another
	// one by itself, so the model of its answers is no choice.
	Chosen *ChosenModel
}

// ChosenModel is what the command /model did.
type ChosenModel struct {
	// Asked is what the user typed after the command, "" when the menu was used.
	Asked string
	// Usual says that it is no model in particular but the agent's default.
	Usual bool
	// Name is the readable name, and Window what was said of it.
	Name   string
	Window runtime.Window
	// ID is what the provider calls it, "" when it has not answered yet.
	ID string
	// At is when, zero when the line does not say.
	At time.Time
}

// modelCommand is what a line says about the command /model.
type modelCommand struct {
	asks   bool // the command itself, with what was typed after it
	asked  string
	chosen *ChosenModel // what came of it
}

// lastLimits let a long run be searched for a choice that was made at its start.
var lastLimits = limits{read: maxOneRead, chunk: 256 << 10}

// ReadLastSetup reads what the agent had last since file.Started. With onlyMode it stops at the
// permission mode.
func ReadLastSetup(file File, onlyMode bool) (LastSetup, error) {
	// To take back a message does not take back what was chosen after it.
	file.written = file.Format == runtime.TranscriptFormatClaude
	r, err := open(file, lastLimits)
	if err != nil {
		return LastSetup{}, err
	}
	defer r.f.Close()
	search := lastSearch{onlyMode: onlyMode, codex: file.Format == runtime.TranscriptFormatCodex, ids: map[string]string{}}
	err = r.eachBack(func(raw []byte) (more bool) {
		if !search.wants(raw) {
			return !isBefore(raw, file.Started)
		}
		line := r.parse(raw)
		if line.at != nil && line.at.Before(file.Started) {
			return false
		}
		return search.take(line)
	})
	return search.result(), err
}

// isBefore reports that the line has a time, which is before that.
func isBefore(raw []byte, at time.Time) bool {
	var line struct {
		Timestamp string `json:"timestamp"`
	}
	if at.IsZero() || !bytes.Contains(raw, []byte(`"timestamp"`)) || json.Unmarshal(raw, &line) != nil {
		return false
	}
	said := parseTime(line.Timestamp)
	return said != nil && said.Before(at)
}

// lastSearch goes from the end of a conversation back.
type lastSearch struct {
	onlyMode, codex bool
	out             LastSetup
	// timeless is a mode whose line has no time. It counts when one before it is of this run.
	timeless string
	// paired says that the command of the choice was found.
	paired bool
	ids    map[string]string // of the models that answered, by name
}

// wants saves the reading of lines that can say nothing more.
func (l *lastSearch) wants(raw []byte) bool {
	has := func(marks ...string) bool {
		for _, mark := range marks {
			if bytes.Contains(raw, []byte(mark)) {
				return true
			}
		}
		return false
	}
	switch {
	case l.codex:
		return has(`"turn_context"`, `"thread_settings_applied"`)
	case l.out.Mode == "" || !l.onlyMode && l.out.Effort == "":
		return true
	}
	return has("Set model to ", "<command-name>/model<")
}

func (l *lastSearch) take(line parsed) (more bool) {
	said := line.setup
	if l.codex {
		if said.Model != "" {
			l.out = LastSetup{Mode: said.Mode, Effort: said.Effort, ModelID: said.ModelID}
			if said.Permissions != "" {
				l.out.Mode = said.Permissions
			}
		}
		return said.Model == ""
	}
	l.takeMode(line)
	if l.out.Effort == "" {
		l.out.Effort = said.Effort
	}
	if said.ModelID != "" && l.ids[said.Model] == "" {
		l.ids[said.Model] = said.ModelID
	}
	chosen := l.out.Chosen
	switch {
	case chosen == nil && line.command.chosen != nil:
		l.out.Chosen = line.command.chosen
		if line.at != nil {
			l.out.Chosen.At = *line.at
		}
	case chosen != nil && line.command.asks && !l.paired:
		chosen.Asked, l.paired = line.command.asked, true
	}
	if l.paired {
		return l.out.Mode == "" || l.out.Effort == ""
	}
	return !l.onlyMode || l.out.Mode == ""
}

func (l *lastSearch) takeMode(line parsed) {
	switch {
	case l.out.Mode != "":
	case line.at == nil:
		if l.timeless == "" {
			l.timeless = line.setup.Mode
		}
	case l.timeless != "":
		l.out.Mode = l.timeless
	default:
		l.out.Mode = line.setup.Mode
	}
}

func (l *lastSearch) result() LastSetup {
	out := l.out
	if out.Mode == "" && l.timeless != "" {
		out.Mode, out.ModeUnsure = l.timeless, true
	}
	if out.Chosen != nil {
		chosen := *out.Chosen
		chosen.ID = l.ids[chosen.Name]
		out.Chosen = &chosen
	}
	return out
}

// eachBack calls do with every whole line from the last to the first, while it wants more and as far
// as the limits go.
func (r *reading) eachBack(do func(raw []byte) (more bool)) error {
	var buf []byte
	for start := r.size; ; {
		for len(buf) > 0 {
			nl := bytes.LastIndexByte(buf[:len(buf)-1], '\n')
			if nl < 0 && start > 0 {
				break
			}
			if !do(bytes.TrimSpace(buf[nl+1:])) {
				return nil
			}
			buf = buf[:nl+1]
		}
		size := min(max(r.lim.chunk, int64(len(buf))), start, r.left)
		if size <= 0 {
			return nil
		}
		chunk, err := r.readAt(start-size, size)
		if err != nil {
			return err
		}
		start -= size
		buf = append(chunk, buf...)
	}
}

var claudeAsked = regexp.MustCompile(`(?s)<command-name>/model</command-name>.*<command-args>([^<]*)</command-args>`)

// claudeModelCommand reads the command /model and what Claude answered to it, each a line.
func claudeModelCommand(l claudeLine) modelCommand {
	var text string
	switch {
	case l.Type == "system" && l.Subtype == "local_command":
		text = l.Content
	case l.Type != "user" || json.Unmarshal(l.Message.Content, &text) != nil:
		return modelCommand{}
	}
	if transcript.ClaudeCommand(text) {
		if m := claudeAsked.FindStringSubmatch(text); m != nil {
			return modelCommand{asks: true, asked: strings.TrimSpace(m[1])}
		}
		return modelCommand{}
	}
	set := claudeCommandSetup(text)
	if set.Model == "" {
		return modelCommand{}
	}
	return modelCommand{chosen: &ChosenModel{Name: set.Model, Window: set.Window, Usual: runtime.ClaudeChoseUsual(claudePrintedText(text))}}
}
