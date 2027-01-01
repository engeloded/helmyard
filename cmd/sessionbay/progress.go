package main

import (
	"flag"
	"fmt"
	"io"
	"net/url"
	"slices"
	"strings"

	"github.com/engeloded/sessionbay/internal/api"
	"github.com/engeloded/sessionbay/internal/store"
)

// several is a flag that can be given more than once.
type several []string

func (s *several) String() string     { return strings.Join(*s, ", ") }
func (s *several) Set(v string) error { *s = append(*s, v); return nil }

// progressCommand reports how far the calling session is, or shows what was reported.
func progressCommand() func([]string, io.Writer, io.Writer) int {
	var session, group *string
	var current *int
	var remove *bool
	var steps, links several
	return sessionCommand("progress", func(f *flag.FlagSet) {
		steps, links = nil, nil
		session = f.String("session", "", "another session's id")
		group = f.String("group", "", "a group's key, as in the list, for a tool outside every session")
		f.String("title", "", "what the work is")
		f.String("status", "", "how it stands")
		f.String("blocker", "", "what holds it up; empty when nothing does")
		current = f.Int("current", 0, "the number of the step under way, from 1")
		remove = f.Bool("clear", false, "remove the report")
		f.Var(&steps, "step", "a step; all of them, in order")
		f.Var(&links, "link", "LABEL=URL; all of them")
	}, func(c *call) error {
		if len(c.args)+len(c.tail) > 0 || *session != "" && *group != "" {
			return errUsage
		}
		of, id := "session", *session
		if *group != "" {
			of, id = "group", *group
		} else if id == "" {
			var err error
			if id, err = own(); err != nil {
				return err
			}
		}
		body := map[string]any{}
		c.flags.Visit(func(f *flag.Flag) {
			switch f.Name {
			case "title", "status", "blocker":
				body[f.Name] = f.Value.String()
			case "current":
				body["current"] = *current
			case "step":
				// --step "" removes them.
				body["steps"] = slices.DeleteFunc(slices.Clone(steps), func(s string) bool { return s == "" })
			case "link":
				body["links"] = progressLinks(links)
			}
		})
		path := "/api/progress?" + url.Values{of: {id}}.Encode()
		switch {
		case *remove && len(body) > 0:
			return errUsage
		case *remove:
			var got struct{}
			if err := c.do("DELETE", path, nil, &got); err != nil {
				return err
			}
			fmt.Fprintln(c.stdout, "removed")
			return nil
		case len(body) == 0:
			var got struct {
				Items []api.Progress `json:"items"`
			}
			if err := c.do("GET", path, nil, &got); err != nil {
				return err
			}
			for _, p := range got.Items {
				printProgress(c.stdout, p)
			}
			return nil
		}
		body[of] = id
		var got struct {
			Progress api.Progress `json:"progress"`
		}
		if err := c.do("PATCH", "/api/progress", body, &got); err != nil {
			return err
		}
		fmt.Fprintln(c.stdout, "shown on", got.Progress.GroupKey)
		return nil
	})
}

// progressLinks splits each at its first "=" that stands before the address. The daemon checks them.
func progressLinks(in []string) []store.ProgressLink {
	out := []store.ProgressLink{}
	for _, one := range in {
		if one == "" {
			continue // --link "" removes them
		}
		label, address, ok := strings.Cut(one, "=")
		if !ok || strings.Contains(label, "://") {
			label, address = "", one
		}
		out = append(out, store.ProgressLink{Label: label, URL: address})
	}
	return out
}

func printProgress(out io.Writer, p api.Progress) {
	fmt.Fprintf(out, "%s\t%s\n", p.GroupKey, p.Title)
	for i, step := range p.Steps {
		mark := " "
		if i+1 == p.Current {
			mark = ">"
		}
		fmt.Fprintf(out, "%s %d. %s\n", mark, i+1, step)
	}
	for _, line := range [][2]string{{"status", p.Status}, {"blocker", p.Blocker}} {
		if line[1] != "" {
			fmt.Fprintf(out, "%s: %s\n", line[0], line[1])
		}
	}
	for _, link := range p.Links {
		fmt.Fprintf(out, "%s: %s\n", link.Label, link.URL)
	}
}
