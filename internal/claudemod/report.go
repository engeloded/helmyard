package claudemod

import (
	"encoding/json"
	"errors"
	"regexp"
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

// TwoModels is the name of a choice that stands for one model in plan mode and another one elsewhere.
const TwoModels = "opusplan"

// Report is what the plugin says of the Claude that it runs in.
type Report struct {
	Run          string `json:"run"`
	Conversation string `json:"conversation"`
	// Model is the one that runs now, by its ID. Claude can have taken it by itself.
	Model string `json:"model"`
	// Mode is the permission mode as Claude calls it.
	Mode string `json:"mode"`
	// Began is the model that it started with, "" once that was told.
	Began string `json:"began"`
	// Choice is set when the user has chosen a model since the last report.
	Choice *Choice `json:"choice"`
	// Effort is set when the last turn had another one than the turn before.
	Effort string `json:"effort"`
}

// Choice is a model that the user chose.
type Choice struct {
	// Asked is the name it was chosen by, such as "opus[1m]", nil for Claude's default.
	Asked *string `json:"asked"`
	// Model is the ID of what that stands for.
	Model string `json:"model"`
}

// ErrBadReport refuses what the plugin does not send.
var ErrBadReport = errors.New("claudemod: not a report")

var (
	idPattern     = regexp.MustCompile(`^[0-9a-zA-Z-]{1,64}$`)
	modelPattern  = regexp.MustCompile(`^[0-9A-Za-z][!-~]{0,199}$`)
	modePattern   = regexp.MustCompile(`^[a-zA-Z]{1,32}$`)
	effortPattern = regexp.MustCompile(`^(?:[a-z][a-z0-9_-]{0,31})?$`)
)

// Read checks all that a report says: some of it is an option of the next start.
func Read(body []byte) (Report, error) {
	var r Report
	if err := json.Unmarshal(body, &r); err != nil {
		return Report{}, ErrBadReport
	}
	isGood := idPattern.MatchString(r.Run) && idPattern.MatchString(r.Conversation) && modelPattern.MatchString(r.Model) &&
		modePattern.MatchString(r.Mode) && effortPattern.MatchString(r.Effort) && (r.Began == "" || modelPattern.MatchString(r.Began))
	if c := r.Choice; c != nil {
		isGood = isGood && modelPattern.MatchString(c.Model) && (c.Asked == nil || modelPattern.MatchString(*c.Asked))
	}
	if !isGood {
		return Report{}, ErrBadReport
	}
	return r, nil
}
