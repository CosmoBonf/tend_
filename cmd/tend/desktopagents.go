//go:build unix

package main

import (
	"encoding/json"
	"fmt"

	"github.com/auth-com-br/tend/internal/agent"

	"github.com/auth-com-br/tend/internal/config"
	"github.com/auth-com-br/tend/internal/proto"
	"github.com/auth-com-br/tend/internal/ui"
)

// The agents the window can start in a group, as tend's "new agent..." menu
// offers them (tui_groupagent.go): those installed on the server's machine,
// each with its accounts after it.

type desktopAgentChoice struct {
	// Arg names the agent and the account (ui.AgentChoiceArg): what the
	// window hands back to have the command.
	Arg   string `json:"arg"`
	Label string `json:"label"`
	ID    string `json:"id"`
}

func desktopAccounts() []config.Account {
	if c, err := config.LoadLenient(); err == nil {
		return c.Accounts
	}
	return nil
}

func (b *desktopBridge) desktopCatalog() ([]proto.AgentStatus, error) {
	c, err := b.current()
	if err != nil {
		return nil, err
	}
	res, err := c.AgentsCatalog()
	return res.Agents, err
}

func (b *desktopBridge) desktopAgents() (any, error) {
	list, err := b.desktopCatalog()
	if err != nil {
		return nil, err
	}
	out := []desktopAgentChoice{}
	for _, a := range withAccounts(installedAgents(list), desktopAccounts()) {
		label := a.Name
		if a.Account != "" {
			label += " · " + a.Account
		}
		out = append(out, desktopAgentChoice{Arg: ui.AgentChoiceArg(a), Label: label, ID: a.ID})
	}
	return out, nil
}

// desktopAgentCommand is the pane a choice starts: its name, its command
// and the agent it runs, for the window's tab.new.
func (b *desktopBridge) desktopAgentCommand(arg string) (any, error) {
	id, accountName := ui.ParseAgentChoiceArg(arg)
	list, err := b.desktopCatalog()
	if err != nil {
		return nil, err
	}
	var agent proto.AgentStatus
	for _, a := range list {
		if a.ID == id {
			agent = a
		}
	}
	if agent.ID == "" {
		return nil, fmt.Errorf("%s is not installed", id)
	}
	var account config.Account
	for _, acc := range desktopAccounts() {
		if acc.Agent == id && acc.Name == accountName {
			account = acc
		}
	}
	if accountName != "" && account.Name == "" {
		return nil, fmt.Errorf("no account %q for %s", accountName, agent.Name)
	}
	name, command := agentPaneCommand(agent, account)
	return map[string]any{"name": name, "command": command, "agent": agent.ID}, nil
}

// desktopResume is the pane that resumes a conversation, as the sessions
// list's resumeSession starts it, and the command that would, for one held
// in a folder this machine cannot start in.
func desktopResume(raw json.RawMessage) (any, error) {
	var a struct {
		Agent string `json:"agent"`
		ID    string `json:"id"`
		Dir   string `json:"dir"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, err
	}
	argv, ok := agent.Resume(agent.PersistedSession{
		Source: "tend:" + a.Agent, Agent: a.Agent, Session: agent.SessionRef{ID: a.ID},
	})
	if !ok {
		return nil, fmt.Errorf("tend does not know how to resume a %s session", a.Agent)
	}
	return map[string]any{
		"command": append([]string{"/bin/sh", "-c", resumeScript, "tend-resume"}, argv...),
		"typed":   "cd " + shellQuote(a.Dir) + " && " + shellJoin(argv),
	}, nil
}

// desktopInstall is the pane that installs an agent, as the agent
// manager's installAgent runs it.
func (b *desktopBridge) desktopInstall(id string) (any, error) {
	list, err := b.desktopCatalog()
	if err != nil {
		return nil, err
	}
	for _, a := range list {
		if a.ID == id {
			if a.InstallCommand == "" {
				return nil, fmt.Errorf("%s cannot be installed from here", a.Name)
			}
			return map[string]any{"command": []string{"/bin/sh", "-c", installScript, "tend-install", a.InstallCommand, a.Name}, "name": "install " + a.ID}, nil
		}
	}
	return nil, fmt.Errorf("no agent %q", id)
}
