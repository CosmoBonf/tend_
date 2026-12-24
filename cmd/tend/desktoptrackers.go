//go:build unix

package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/auth-com-br/tend/internal/config"
	"github.com/auth-com-br/tend/internal/glitchtip"
	"github.com/auth-com-br/tend/internal/keyring"
	"github.com/auth-com-br/tend/internal/tickets"
)

// The window's Errors and Tickets: the servers and accounts tend's terminal
// panels keep (tui_errors.go, tui_tickets.go), read from the same settings
// with the tokens from the system keyring, and asked through the same
// clients. Connecting a new one is the terminal panel's, which validates
// it and writes the keyring: the window lists what is connected.

type desktopTrackerAsk struct {
	Op      string `json:"op"`
	Source  string `json:"source"`
	Status  string `json:"status"`
	Query   string `json:"query"`
	Org     string `json:"org"`
	Issue   string `json:"issue"`
	Scope   string `json:"scope"`
	Filter  int    `json:"filter"`
	Ref     string `json:"ref"`
	Body    string `json:"body"`
	Project string `json:"project"`
}

// desktopToken is a token as the settings give it: itself, or the one the
// keyring keeps under its name.
func desktopToken(value string) (string, error) {
	if name, ok := keyring.Name(value); ok {
		return keyring.Get(name)
	}
	return value, nil
}

func desktopErrors(raw json.RawMessage) (any, error) {
	var a desktopTrackerAsk
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, err
	}
	cfg, err := config.LoadLenient()
	if err != nil {
		return nil, err
	}
	sources := cfg.ErrorSources()
	if a.Op == "sources" {
		names := []string{}
		for _, s := range sources {
			names = append(names, s.Name)
		}
		return map[string]any{"sources": names, "chosen": cfg.Errors.Source}, nil
	}
	var src *config.NamedErrorSource
	for i := range sources {
		if sources[i].Name == a.Source || a.Source == "" && i == 0 {
			src = &sources[i]
		}
	}
	if src == nil {
		return nil, fmt.Errorf("no error server is connected: connect one in tend's Errors panel")
	}
	token, err := desktopToken(src.Token)
	if err != nil {
		return nil, fmt.Errorf("the token of %s could not be read from the keyring: %w", src.Name, err)
	}
	c := glitchtip.New(src.URL, token)
	switch a.Op {
	case "projects":
		return c.Projects()
	case "issues":
		projects, err := c.Projects()
		if err != nil {
			return nil, err
		}
		if a.Project != "" {
			var only []glitchtip.Project
			for _, p := range projects {
				if p.Org+"/"+p.Slug == a.Project {
					only = append(only, p)
				}
			}
			projects = only
		}
		status := a.Status
		if status == "" {
			status = glitchtip.StatusUnresolved
		}
		list, err := c.Issues(projects, status, a.Query)
		if list == nil {
			list = []glitchtip.Issue{}
		}
		return list, err
	case "latest":
		ev, err := c.Latest(a.Org, a.Issue)
		if err != nil {
			return nil, err
		}
		var issue glitchtip.Issue
		_ = json.Unmarshal([]byte(a.Body), &issue)
		return map[string]any{"event": ev, "prompt": glitchtip.FixPrompt(issue, ev)}, nil
	case "status":
		return nil, c.SetStatus(a.Org, a.Issue, a.Status)
	}
	return nil, fmt.Errorf("no errors %q", a.Op)
}

func desktopTickets(raw json.RawMessage) (any, error) {
	var a desktopTrackerAsk
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, err
	}
	cfg, err := config.LoadLenient()
	if err != nil {
		return nil, err
	}
	sources := cfg.TicketSources()
	if a.Op == "sources" {
		out := []map[string]string{}
		for _, s := range sources {
			out = append(out, map[string]string{"name": s.Name, "kind": s.Kind})
		}
		return map[string]any{"sources": out, "chosen": cfg.Tickets.Source}, nil
	}
	var src *config.NamedTicketSource
	for i := range sources {
		if sources[i].Name == a.Source || a.Source == "" && i == 0 {
			src = &sources[i]
		}
	}
	if src == nil {
		return nil, fmt.Errorf("no tracker account is connected: connect one in tend's Tickets panel")
	}
	token, err := desktopToken(src.Token)
	if err != nil {
		return nil, fmt.Errorf("the token of %s could not be read from the keyring: %w", src.Name, err)
	}
	c, err := tickets.New(tickets.Account{Kind: tickets.Kind(src.Kind), URL: src.URL, Email: src.Email, Token: token})
	if err != nil {
		return nil, err
	}
	switch a.Op {
	case "scopes":
		return c.Scopes()
	case "list":
		f := tickets.FilterOpen
		if a.Filter >= 0 && a.Filter < len(tickets.Filters) {
			f = tickets.Filters[a.Filter]
		}
		list, err := c.List(a.Scope, f, strings.TrimSpace(a.Query))
		if list == nil {
			list = []tickets.Ticket{}
		}
		return list, err
	case "get":
		d, err := c.Get(a.Ref)
		if err != nil {
			return nil, err
		}
		return map[string]any{"detail": d, "prompt": tickets.FixPrompt(d)}, nil
	case "comment":
		return nil, c.Comment(a.Ref, a.Body)
	case "close":
		return nil, c.Close(a.Ref)
	}
	return nil, fmt.Errorf("no tickets %q", a.Op)
}
