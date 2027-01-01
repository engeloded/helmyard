package claudemod

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
)

// PluginOption is how Claude is told to load a plugin from a folder.
const PluginOption = "--plugin-dir"

// Path is where the plugin in the Claude of a session reports.
func Path(session string) string { return "/api/sessions/" + session + "/chat/reported" }

// Header carries the secret of the session with each report.
const Header = "X-Helmyard-Report"

const (
	// URLEnv, SecretEnv and the variable with the run's id are all that the plugin reads of Helmyard.
	URLEnv    = "HELMYARD_REPORT_URL"
	SecretEnv = "HELMYARD_REPORT_SECRET" //nolint:gosec // the name of a variable, not what it holds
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
	// Began is the model that it started with, "" once that was told, and where the configuration says
	// what the default stands for.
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
	// Model is the ID of what that stands for, "" for a default that is for the configuration to say.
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
		isGood = isGood && c.At > 0 && (c.Asked == nil && c.Model == "" || modelPattern.MatchString(c.Model)) &&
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
