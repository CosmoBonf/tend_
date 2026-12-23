package main

import (
	"fmt"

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
