package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/url"
	"slices"
	"strings"
	"sync"
	"text/tabwriter"
	"time"

	"github.com/engeloded/sessionbay/internal/appdir"
	"github.com/engeloded/sessionbay/internal/client"
	"github.com/engeloded/sessionbay/internal/harness"
)

const (
	effortHelp     = "`LEVEL` of reasoning, such as low, medium, high, xhigh or max; each model has its own, listed below; by default the agent's own"
	permissionHelp = "ask, accept_edits, plan, auto or yolo"
	// helpWait is how long help waits for the agents to tell their models.
	helpWait = 20 * time.Second
)

// helpOf prints the help of the commands that have more to choose from than the usage tells.
var helpOf = map[string]func(io.Writer, *flag.FlagSet){
	"launch": func(out io.Writer, f *flag.FlagSet) {
		fmt.Fprint(out, "usage: sessionbay launch [flags] [-- PROMPT]\n       sessionbay launch --shell [flags]\n\n")
		printFlags(out, f)
		printAgents(out)
	},
	"resume": func(out io.Writer, f *flag.FlagSet) {
		fmt.Fprint(out, "usage: sessionbay resume ID [flags]\n       sessionbay resume [--agent NAME [ID]] [flags]\n\n")
		printFlags(out, f)
		printAgents(out)
	},
	"remote": func(out io.Writer, _ *flag.FlagSet) {
		fmt.Fprint(out, "usage:\n"+remoteUsage)
	},
}

func printFlags(out io.Writer, f *flag.FlagSet) {
	table := tabwriter.NewWriter(out, 0, 8, 2, ' ', 0)
	f.VisitAll(func(one *flag.Flag) {
		value, about := flag.UnquoteUsage(one)
		if !slices.Contains([]string{"", "false", "0", "0s"}, one.DefValue) && !strings.Contains(about, "default") {
			about += " (default " + one.DefValue + ")"
		}
		fmt.Fprintf(table, "  --%s\t%s\n", strings.TrimSpace(one.Name+" "+value), about)
	})
	table.Flush()
}

type offered struct {
	models []harness.Model
	err    error
}

// printAgents lists what the agents on this machine offer, as the daemon tells it.
func printAgents(out io.Writer) {
	ctx, cancel := context.WithTimeout(context.Background(), helpWait)
	defer cancel()
	var agents struct {
		Default string `json:"default"`
		Items   []struct {
			Name   string   `json:"name"`
			Models []string `json:"models"`
		} `json:"items"`
	}
	daemon, err := toDaemon()
	if err == nil {
		err = get(ctx, daemon, "/api/agents", &agents)
	}
	if err != nil {
		fmt.Fprintf(out, "\nThe agents, their models and efforts are not listed: %v\n", err)
		return
	}
	answers := make([]offered, len(agents.Items))
	var asking sync.WaitGroup
	for i, a := range agents.Items {
		asking.Go(func() {
			var answer struct {
				Models []harness.Model `json:"models"`
			}
			err := get(ctx, daemon, "/api/agents/"+url.PathEscape(a.Name)+"/models", &answer)
			answers[i] = offered{answer.Models, err}
		})
	}
	asking.Wait()
	for i, a := range agents.Items {
		usual := ""
		if a.Name == agents.Default {
			usual = " (default)"
		}
		fmt.Fprintf(out, "\n--agent %s%s\n", a.Name, usual)
		if err := answers[i].err; err != nil {
			fmt.Fprintf(out, "  its models are not known: %v\n", err)
		}
		printModels(out, a.Models, answers[i].models)
	}
}

// printModels lists those that the configuration allows, or else all that the agent offers.
func printModels(out io.Writer, allowed []string, models []harness.Model) {
	efforts := map[string][]string{}
	var ids []string
	for _, m := range models {
		efforts[m.ID] = m.Efforts
		ids = append(ids, m.ID)
	}
	if len(allowed) > 0 {
		ids = allowed
	}
	table := tabwriter.NewWriter(out, 0, 8, 2, ' ', 0)
	for _, id := range ids {
		row := "  --model " + id
		if len(efforts[id]) > 0 {
			row += "\t--effort " + strings.Join(efforts[id], "|")
		}
		fmt.Fprintln(table, row)
	}
	table.Flush()
}

func toDaemon() (*client.Client, error) {
	dataDir, err := appdir.DataDir()
	if err != nil {
		return nil, err
	}
	return client.Open(dataDir)
}

func get(ctx context.Context, daemon *client.Client, path string, into any) error {
	raw, err := daemon.Do(ctx, "GET", path, nil)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, into)
}
