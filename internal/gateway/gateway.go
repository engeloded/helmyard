// Package gateway lists the models of the endpoint that an agent sends its requests to instead of
// its maker's. It only lists: it never asks a model anything.
package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const (
	timeout   = 5 * time.Second
	maxAnswer = 4 << 20
	maxModels = 1000
	maxName   = 100
	maxHops   = 3
)

// idPattern is what providers call their models, also with an ending such as "[1m]".
var idPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@+-]{0,127}(?:\[[A-Za-z0-9]{1,16}\])?$`)

// Endpoint is where the list is, with what the agent proves itself with. Neither the headers nor the
// query are for a log or an answer: they can hold a key. So can the address, so no error has it.
type Endpoint struct {
	URL    string
	Header map[string]string
	Query  map[string]string
}

// Model is one that the endpoint lists.
type Model struct {
	ID string
	// Name is what the endpoint calls it for people, "" when it does not say.
	Name string
}

// Models asks the endpoint once.
func (e Endpoint) Models(ctx context.Context) ([]Model, error) {
	at, err := e.address()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, at.String(), nil)
	if err != nil {
		return nil, errors.New("gateway: the address is not understood")
	}
	req.Header.Set("Accept", "application/json")
	for name, value := range e.Header {
		req.Header.Set(name, value)
	}
	transport := &http.Transport{Proxy: http.ProxyFromEnvironment, DisableKeepAlives: true, MaxResponseHeaderBytes: 64 << 10}
	client := &http.Client{Transport: transport, CheckRedirect: func(to *http.Request, via []*http.Request) error {
		if len(via) > maxHops || to.URL.Scheme != at.Scheme || to.URL.Host != at.Host {
			return errors.New("it leads to another address")
		}
		return nil
	}}
	res, err := client.Do(req)
	if err != nil {
		var where *url.Error
		if errors.As(err, &where) {
			err = where.Err
		}
		return nil, fmt.Errorf("gateway: no answer: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("gateway: it answered %d", res.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxAnswer+1))
	if err != nil {
		return nil, fmt.Errorf("gateway: its answer broke off: %w", err)
	}
	if len(raw) > maxAnswer {
		return nil, errors.New("gateway: its answer is too long")
	}
	return read(raw)
}

// address refuses to send a key where others on the way could read it.
func (e Endpoint) address() (*url.URL, error) {
	at, err := url.Parse(e.URL)
	if err != nil || at.Host == "" || at.User != nil {
		return nil, errors.New("gateway: the address is not understood")
	}
	if at.Scheme != "https" && (at.Scheme != "http" || !isLoopback(at.Hostname())) {
		return nil, errors.New("gateway: only https, or http on this machine, is asked")
	}
	query := at.Query()
	for name, value := range e.Query {
		query.Set(name, value)
	}
	at.RawQuery = query.Encode()
	return at, nil
}

func isLoopback(host string) bool {
	ip := net.ParseIP(host)
	return strings.EqualFold(host, "localhost") || ip != nil && ip.IsLoopback()
}

func read(raw []byte) ([]Model, error) {
	var answer struct {
		Data []struct {
			ID          string `json:"id"`
			DisplayName string `json:"display_name"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &answer); err != nil {
		return nil, errors.New("gateway: its answer is no list of models")
	}
	var models []Model
	seen := map[string]bool{}
	for _, one := range answer.Data {
		if !idPattern.MatchString(one.ID) || seen[one.ID] || len(models) == maxModels {
			continue
		}
		seen[one.ID] = true
		name := strings.Join(strings.Fields(one.DisplayName), " ")
		if len(name) > maxName {
			name = ""
		}
		models = append(models, Model{ID: one.ID, Name: name})
	}
	if len(models) == 0 {
		return nil, errors.New("gateway: it lists no models")
	}
	return models, nil
}
