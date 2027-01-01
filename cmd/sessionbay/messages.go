package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"text/tabwriter"
	"time"

	"github.com/google/uuid"

	"github.com/engeloded/sessionbay/internal/api"
	"github.com/engeloded/sessionbay/internal/client"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/tmux"
)

// messagePoll is how often a command that waits asks what became of its message.
var messagePoll = time.Second

// daemonAway is how long a command that waits puts up with a daemon that is not there, such as
// while it is upgraded. Messages and events are kept meanwhile.
var daemonAway = 2 * time.Minute

type messageAnswer struct {
	Message api.Message `json:"message"`
}

// errNotDelivered comes with what became of the message.
var errNotDelivered = errors.New("the message was not delivered")

func messagePath(id string) string { return "/api/messages/" + url.PathEscape(id) }

func sendCommand() func([]string, io.Writer, io.Writer) int {
	var wait, expires *time.Duration
	var async *bool
	var id *string
	return sessionCommand("send", func(f *flag.FlagSet) {
		wait = f.Duration("wait", 0, "wait so long until it is delivered, then give it up")
		async = f.Bool("async", false, "return at once; this is what happens without --wait")
		expires = f.Duration("expires", 0, "how long it may wait to be delivered; by default 24h")
		id = f.String("id", "", "an id of your own: a message with the same id is not sent twice")
	}, func(c *call) error {
		if len(c.args) != 2 || len(c.tail) > 0 || *wait < 0 || *expires < 0 || *wait > 0 && (*async || *expires > 0) {
			return errUsage
		}
		text, err := readMessage(c.args[1])
		if err != nil {
			return err
		}
		if *id == "" {
			*id = uuid.NewString()
		}
		// A message that is waited for expires with the wait, so that a timeout means that nothing
		// was typed and nothing will be.
		life := max(*wait, *expires)
		body := map[string]any{"id": *id, "to": c.args[0], "from": os.Getenv(tmux.SessionEnv), "text": text,
			"expires_in": int64((life + time.Second - 1) / time.Second), "quiet": *wait > 0}
		var got messageAnswer
		if *wait == 0 {
			if err := c.do("POST", "/api/messages", body, &got); err != nil {
				return err
			}
			fmt.Fprintln(c.stdout, got.Message.ID)
			return nil
		}
		if _, err := c.ask("POST", "/api/messages", body, &got); err != nil {
			return err
		}
		return c.awaitMessage(got.Message.ID, 0)
	})
}

// readMessage reads the file, or standard input for "-".
func readMessage(path string) (string, error) {
	if path == "-" {
		path = "/dev/stdin"
	}
	return readPrompt(path)
}

// awaitMessage returns once the message has ended, or after limit, 0 for none.
func (c *call) awaitMessage(id string, limit time.Duration) error {
	started, answered := time.Now(), time.Now()
	for ; ; time.Sleep(messagePoll) {
		var got messageAnswer
		raw, err := c.ask("GET", messagePath(id), nil, &got)
		if errors.Is(err, client.ErrNoDaemon) && time.Since(answered) < daemonAway {
			continue
		}
		if err != nil {
			return fmt.Errorf("message %s: %w", id, err)
		}
		answered = time.Now()
		if !got.Message.State.Ended() && (limit == 0 || time.Since(started) < limit) {
			continue
		}
		if err := c.printJSON(raw); err != nil {
			return err
		}
		fmt.Fprintf(c.stdout, "%s: %s\n", id, got.Message.Says)
		if got.Message.State != store.MailDelivered {
			// Also beside the output, which a script may keep to itself.
			return fmt.Errorf("%w: %s", errNotDelivered, got.Message.Says)
		}
		return nil
	}
}

func messageCommand() func([]string, io.Writer, io.Writer) int {
	var session *string
	var limit *time.Duration
	return sessionCommand("message", func(f *flag.FlagSet) {
		session = f.String("session", "", "only those to and from this session")
		limit = f.Duration("timeout", 0, "how long to wait; by default until it has ended")
	}, func(c *call) error {
		if len(c.tail) > 0 || len(c.args) == 0 {
			return errUsage
		}
		if c.args[0] == "list" && len(c.args) == 1 {
			return c.listMessages(*session)
		}
		if len(c.args) != 2 || c.args[1] == "" {
			return errUsage
		}
		id := c.args[1]
		var got messageAnswer
		switch c.args[0] {
		case "status":
			if err := c.do("GET", messagePath(id), nil, &got); err != nil {
				return err
			}
		case "cancel":
			by := url.Values{"by": {os.Getenv(tmux.SessionEnv)}}
			if err := c.do("DELETE", messagePath(id)+"?"+by.Encode(), nil, &got); err != nil {
				return err
			}
		case "wait":
			return c.awaitMessage(id, *limit)
		default:
			return errUsage
		}
		fmt.Fprintf(c.stdout, "%s: %s\n", id, got.Message.Says)
		return nil
	})
}

func (c *call) listMessages(session string) error {
	var got struct {
		Items []api.Message `json:"items"`
	}
	path := "/api/messages"
	if session != "" {
		path += "?session=" + url.QueryEscape(session)
	}
	if err := c.do("GET", path, nil, &got); err != nil {
		return err
	}
	table := tabwriter.NewWriter(c.stdout, 0, 8, 2, ' ', 0)
	fmt.Fprintln(table, "ID\tFROM\tTO\tSENT\tSTATE")
	for _, m := range got.Items {
		from := m.From
		if from == "" {
			from = m.FromName
		}
		if from == "" {
			from = "-"
		}
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\n", m.ID, from, m.To, m.CreatedAt.Local().Format("2006-01-02 15:04"), m.Says)
	}
	return table.Flush()
}
