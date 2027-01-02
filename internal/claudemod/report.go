package claudemod

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"
)

// PluginOption is how Claude is told to load a plugin from a folder.
const PluginOption = "--plugin-dir"

// Path is where the plugin in the Claude of a session reports.
func Path(session string) string { return "/api/sessions/" + session + "/chat/reported" }

// Header carries the secret of the session with each report.
const Header = "X-SessionBay-Report"

const (
	// URLEnv, SecretEnv and the variable with the run's id are all that the plugin reads of SessionBay.
	URLEnv    = "SESSIONBAY_REPORT_URL"
	SecretEnv = "SESSIONBAY_REPORT_SECRET" //nolint:gosec // the name of a variable, not what it holds
)

// IsTwoModels reports that this names one model for plan mode and another one for the rest.
func IsTwoModels(name string) bool { return strings.TrimSuffix(name, "[1m]") == "opusplan" }

// Report is what the plugin says of the Claude that it runs in.
type Report struct {
	Run          string `json:"run"`
	Conversation string `json:"conversation"`
	// Model is the one that runs now, by its ID. Claude can have taken it by itself.
	Model string `json:"model"`
	// Mode is the permission mode as Claude calls it.
	Mode string `json:"mode"`
	// Elsewhere says that the models are not those that Claude has by itself: another service has them,
	// or the configuration says what their names stand for.
	Elsewhere bool `json:"elsewhere"`
	// Began is the model that it started with, "" once that was told.
	Began string `json:"began"`
	// Choice is set when the user has chosen a model since the last report.
	Choice *Choice `json:"choice"`
	// Effort is set when the last turn had another one than the turn before.
	Effort *Effort `json:"effort"`
}

// Choice is a model that the user chose.
type Choice struct {
	// Asked is the name it was chosen by, such as "opus[1m]", nil for Claude's default.
	Asked *string `json:"asked"`
	// Model is the ID of what that stands for.
	Model string `json:"model"`
	// At is when, in milliseconds since 1970. A report can come long after.
	At int64 `json:"at"`
}

// Effort is the one that a turn had.
type Effort struct {
	Level string `json:"level"`
	// At is when that turn ended, as in Choice.
	At int64 `json:"at"`
}

// IsNews reports that it tells of something that happened, and not only of how things are.
func (r Report) IsNews() bool { return r.Began != "" || r.Choice != nil || r.Effort != nil }

// StillHere is how often the plugin reports when nothing happens.
const StillHere = 30 * time.Second

// ErrBadReport refuses what the plugin does not send.
var ErrBadReport = errors.New("claudemod: not a report")

var (
	idPattern     = regexp.MustCompile(`^[0-9a-zA-Z-]{1,64}$`)
	modelPattern  = regexp.MustCompile(`^[0-9A-Za-z][!-~]{0,199}$`)
	modePattern   = regexp.MustCompile(`^[a-zA-Z]{1,32}$`)
	effortPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)
)

// Read checks all that a report says: some of it is an option of the next start.
func Read(body []byte) (Report, error) {
	var r Report
	if err := json.Unmarshal(body, &r); err != nil {
		return Report{}, ErrBadReport
	}
	isGood := idPattern.MatchString(r.Run) && idPattern.MatchString(r.Conversation) && modelPattern.MatchString(r.Model) &&
		modePattern.MatchString(r.Mode) && (r.Began == "" || modelPattern.MatchString(r.Began))
	if c := r.Choice; c != nil {
		isGood = isGood && c.At > 0 && modelPattern.MatchString(c.Model) &&
			(c.Asked == nil || modelPattern.MatchString(*c.Asked))
	}
	if e := r.Effort; e != nil {
		isGood = isGood && e.At > 0 && effortPattern.MatchString(e.Level)
	}
	if !isGood {
		return Report{}, ErrBadReport
	}
	return r, nil
}
