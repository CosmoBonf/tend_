package ui

import (
	"strings"

	"github.com/mattn/go-runewidth"

	"github.com/auth-com-br/tend/internal/i18n"
	"github.com/auth-com-br/tend/internal/vt"
)

// A context menu is how everything that is not a jump gets done with the
// mouse: closing a pane, renaming a space, splitting where you are pointing.
//
// It exists because the alternative is a key for each of those, and a key for
// each is a list nobody reads. The menu is opened on the thing it acts on, so
// what it will affect is never in question — there is no "current selection"
// to be wrong about.

// Menu action names. They are the commands the client dispatches, so a menu
// item and a key binding end up in the same place.
const (
	MenuClose      = "menu-close"
	MenuRename     = "menu-rename"
	MenuNewTab     = "menu-new-tab"
	MenuNewSpace   = "menu-new-space"
	MenuSplitRight = "menu-split-right"
	MenuSplitDown  = "menu-split-down"
	MenuZoom       = "menu-zoom"
	MenuGoTo       = "menu-go-to"
	MenuGroup      = "menu-group"
	MenuFold       = "menu-fold"
	// MenuMoveBack and MenuMoveOn move a tab or a space one place along its
	// row. herdr has the actions and binds no key to them; a menu is where
	// somebody looking to reorder a tab will look.
	// MenuRenamePane names the pane itself rather than its tab.
	MenuRenamePane = "menu-rename-pane"
	// The worktree actions, herdr's: make one for this space's repository,
	// open one that exists, remove the one this space is.
	MenuNewWorktree    = "menu-new-worktree"
	MenuOpenWorktree   = "menu-open-worktree"
	MenuRemoveWorktree = "menu-remove-worktree"
	// MenuMoveToGroup lists the groups a space can be moved into, and
	// MenuPickGroup is one of them, with its name in Arg — or no name, for
	// taking the space out of the group it is in.
	MenuMoveToGroup = "menu-move-to-group"
	MenuPickGroup   = "menu-pick-group"
	// MenuGroupDir asks for the folder a group's new spaces start in, and
	// MenuGroupDirClear forgets it.
	MenuGroupDir      = "menu-group-dir"
	MenuGroupDirClear = "menu-group-dir-clear"
	// MenuGroupAgent lists the agents installed here, and MenuGroupAgentStart
	// starts the one in Arg in a new space of the group, in its folder.
	MenuGroupAgent      = "menu-group-agent"
	MenuGroupAgentStart = "menu-group-agent-start"
	// MenuGitHub signs in to GitHub, or changes account, in a tab.
	MenuGitHub = "menu-github"
	// MenuGitHubSwitch makes the GitHub account in Arg the active one, and
	// MenuDefaultAccount the account in Arg (AgentChoiceArg) the one its
	// agent starts on; an Arg with no account is the agent's own login.
	MenuGitHubSwitch   = "menu-github-switch"
	MenuDefaultAccount = "menu-default-account"
	// MenuRenameAccount and MenuRemoveAccount ask, for the account in Arg
	// (AgentChoiceArg), its new name, or whether to remove it.
	MenuRenameAccount = "menu-rename-account"
	MenuRemoveAccount = "menu-remove-account"
	// MenuAddAccount asks for the name of a new account of the agent in
	// Arg, and starts the agent on it to log in.
	MenuAddAccount = "menu-add-account"
	// MenuContinueIn offers the agents a pane's task can be handed to, and
	// MenuContinueWith hands it to the one in Arg (docs/MEMORY.md).
	MenuContinueIn   = "continue-in"
	MenuContinueWith = "continue-with"
	// MenuSideBySide opens the "side by side..." popup, to bring a pane
	// open elsewhere beside the pane in view; MenuSendToTab takes a pane
	// into a tab of its own, the way back.
	MenuSideBySide = "menu-side-by-side"
	MenuSendToTab  = "menu-send-to-tab"
	// MenuFiles opens or closes the file explorer panel, prefix+f.
	MenuFiles    = "menu-files"
	MenuMoveBack = "menu-move-back"
	MenuMoveOn   = "menu-move-on"
	// The global menu's, herdr's (`client/shell/global_menu.rs`): the
	// settings screen, the list of keys, re-reading the settings, the
	// release notes, and detaching.
	MenuSettings = "menu-settings"
	MenuKeybinds = "menu-keybinds"
	MenuReload   = "menu-reload"
	MenuWhatsNew = "menu-whats-new"
	MenuDetach   = "menu-detach"
	// MenuAbout opens the about panel (about.go), tend's own: which tend
	// is running, the server's, who makes it and where it lives.
	MenuAbout = "menu-about"
	// MenuMCP opens the MCP manager, and MenuTools the list of every tool
	// tend has, each said in words with its key: tend's own, so that one
	// menu leads to everything for somebody who knows none of the keys.
	MenuMCP   = "menu-mcp"
	MenuTools = "menu-tools"
	// MenuTool opens the tool in Arg (a toolbar id).
	MenuTool = "menu-tool"
	// MenuMCPDo is an action on the MCP manager's row, from its own menu;
	// Arg is the action and the agent it is for, "action:agent".
	MenuMCPDo = "menu-mcp-do"
	// The SSH list's, tend's own: on a connection (its id in the menu's SSH),
	// connect, edit, duplicate, copy the ssh command, and delete, which asks
	// again (MenuSSHDeleteYes); on a group (its name in Group), fold and a
	// new connection in it.
	MenuSSHConnect   = "menu-ssh-connect"
	MenuSSHEdit      = "menu-ssh-edit"
	MenuSSHDuplicate = "menu-ssh-duplicate"
	MenuSSHCopy      = "menu-ssh-copy"
	MenuSSHDelete    = "menu-ssh-delete"
	MenuSSHDeleteYes = "menu-ssh-delete-yes"
	MenuSSHKeep      = "menu-ssh-keep"
	MenuSSHNew       = "menu-ssh-new"
	MenuSSHFold      = "menu-ssh-fold"
	// MenuSSHMove lists the groups a connection can be moved into, and
	// MenuSSHMoveTo is one of them, its name in Arg — or no name, for out of
	// any group; MenuSSHMoveNew asks for a new group's name.
	MenuSSHMove    = "menu-ssh-move"
	MenuSSHMoveTo  = "menu-ssh-move-to"
	MenuSSHMoveNew = "menu-ssh-move-new"
	// MenuSSHNewGroup makes a group, empty; MenuSSHRenameGroup and
	// MenuSSHDeleteGroup rename and forget the one in the menu's Group.
	MenuSSHNewGroup    = "menu-ssh-new-group"
	MenuSSHRenameGroup = "menu-ssh-rename-group"
	MenuSSHDeleteGroup = "menu-ssh-delete-group"
)

// ToolChoice is a tool as the tools menu offers it.
type ToolChoice struct {
	ID, Label string
}

// ToolsMenu lists every tool, said in words.
func ToolsMenu(tools []ToolChoice, x, y int) Menu {
	items := make([]MenuItem, 0, len(tools))
	for _, t := range tools {
		items = append(items, MenuItem{Label: t.Label, Action: MenuTool, Arg: t.ID})
	}
	return Menu{Title: i18n.T("tools"), Items: items, X: x, Y: y}
}

// VersionLine says which tend is running: this client's build, and the
// server's beside it when they differ — which is the server that outlived
// an update, the thing to know before anything else about what it does.
func VersionLine(client, server string) string {
	line := "tend " + DisplayVersion(client)
	if server != "" && DisplayVersion(server) != DisplayVersion(client) {
		line += i18n.T(" · server ") + DisplayVersion(server)
	}
	return line
}

// DisplayVersion is a build as it is shown: a release with its v, anything
// else — "development build" — as it is.
func DisplayVersion(s string) string {
	if s == "" || strings.HasPrefix(s, "v") || !strings.ContainsAny(s[:1], "0123456789") {
		return s
	}
	return "v" + s
}

// GlobalMenu is herdr's global menu, which its sidebar's "menu" button
// opens: settings, keybinds, reload config, the release notes when there
// are any — "update ready" with a dot while they are a release newer than
// the one running, "what's new" otherwise — and detach. tend's opens with
// "about tend", which says which tend is running — herdr shows that on its
// command line only — marked with a dot, as update ready is, while the
// server is another build than this client.
func GlobalMenu(stale, ready, notes bool, x, y int) Menu {
	about := i18n.T("about tend")
	if stale {
		about += " ●"
	}
	items := []MenuItem{{Label: about, Action: MenuAbout}}
	items = append(items, []MenuItem{
		// tend's own, above herdr's: where to find everything else.
		{Label: i18n.T("all tools..."), Action: MenuTools},
		{Label: i18n.T("MCP servers"), Action: MenuMCP},
		{Label: i18n.T("GitHub account..."), Action: MenuGitHub},
		{Label: i18n.T("settings"), Action: MenuSettings},
		{Label: i18n.T("keybinds"), Action: MenuKeybinds},
		{Label: i18n.T("reload config"), Action: MenuReload},
	}...)
	switch {
	case ready:
		items = append(items, MenuItem{Label: i18n.T("update ready ●"), Action: MenuWhatsNew})
	case notes:
		items = append(items, MenuItem{Label: i18n.T("what's new"), Action: MenuWhatsNew})
	}
	return Menu{Title: i18n.T("menu"), Items: append(items, MenuItem{Label: i18n.T("detach"), Action: MenuDetach}), X: x, Y: y}
}

// MenuItem is one line of a menu.
type MenuItem struct {
	Label  string
	Action string
	// Arg carries what an item built at run time is about: which worktree a
	// "open" item opens. Fixed menus leave it empty.
	Arg string
}

// Menu is a popup anchored at the point it was opened on, acting on whichever
// of Pane, Tab and Workspace is set.
type Menu struct {
	Title string
	Items []MenuItem
	// X and Y are where it was opened, which is its top-left corner unless
	// that would put it off the screen.
	X, Y int
	// Selected is the keyboard cursor. The mouse does not use it: clicking an
	// item runs that item, not whatever the cursor was on.
	Selected int

	Pane      uint64
	Tab       uint64
	Workspace uint64
	// Group names the group a group menu acts on, which has no identifier of
	// its own because it has no record of its own.
	Group string
	// Conversation is the agent conversation a "continue in" menu hands on
	// when it is not a pane's: one chosen in the sessions list.
	Conversation string
	// SSH is the saved SSH connection an SSH menu acts on.
	SSH string
}

// SSHMenu is what a right-click on a saved SSH connection offers. open says
// whether it is open in a space, which "connect" then goes to.
func SSHMenu(id, name string, open bool, x, y int) Menu {
	connect := i18n.T("connect")
	if open {
		connect = i18n.T("go to it")
	}
	return Menu{Title: name, SSH: id, X: x, Y: y, Items: []MenuItem{
		{Label: connect, Action: MenuSSHConnect},
		{Label: i18n.T("edit..."), Action: MenuSSHEdit},
		{Label: i18n.T("move to group..."), Action: MenuSSHMove},
		{Label: i18n.T("duplicate"), Action: MenuSSHDuplicate},
		{Label: i18n.T("copy ssh command"), Action: MenuSSHCopy},
		{Label: i18n.T("delete"), Action: MenuSSHDelete},
	}}
}

// SSHMoveMenu lists where a connection can go: each group but the one it is
// in, out of its group when it is in one, and a new group.
func SSHMoveMenu(id, name, current string, groups []string, x, y int) Menu {
	var items []MenuItem
	for _, g := range groups {
		if g != current {
			items = append(items, MenuItem{Label: g, Action: MenuSSHMoveTo, Arg: g})
		}
	}
	if current != "" {
		items = append(items, MenuItem{Label: i18n.T("out of ") + current, Action: MenuSSHMoveTo})
	}
	items = append(items, MenuItem{Label: i18n.T("new group..."), Action: MenuSSHMoveNew})
	return Menu{Title: i18n.T("move ") + name + i18n.T(" to"), SSH: id, X: x, Y: y, Items: items}
}

// SSHDeleteMenu asks once more before a connection, and its password, are
// forgotten.
func SSHDeleteMenu(id, name string, x, y int) Menu {
	return Menu{Title: i18n.T("delete ") + name + "?", SSH: id, X: x, Y: y, Items: []MenuItem{
		{Label: i18n.T("yes, delete it"), Action: MenuSSHDeleteYes},
		{Label: i18n.T("no"), Action: MenuSSHKeep},
	}}
}

// SSHGroupMenu is what a right-click on an SSH group offers.
func SSHGroupMenu(group string, folded bool, x, y int) Menu {
	fold := i18n.T("fold")
	if folded {
		fold = i18n.T("unfold")
	}
	return Menu{Title: group, Group: group, X: x, Y: y, Items: []MenuItem{
		{Label: fold, Action: MenuSSHFold},
		{Label: i18n.T("new connection here..."), Action: MenuSSHNew},
		{Label: i18n.T("rename group..."), Action: MenuSSHRenameGroup},
		{Label: i18n.T("delete group"), Action: MenuSSHDeleteGroup},
	}}
}

// SSHNewMenu is what the ssh list's "new" offers: a connection, or a group
// to put connections in — a folder made first, as in Ásbrú.
func SSHNewMenu(x, y int) Menu {
	return Menu{Title: i18n.T("new"), X: x, Y: y, Items: []MenuItem{
		{Label: i18n.T("new connection..."), Action: MenuSSHNew},
		{Label: i18n.T("new group..."), Action: MenuSSHNewGroup},
		{Label: i18n.T("side by side..."), Action: MenuSideBySide},
	}}
}

// NewSpaceMenu is the spaces list's "new": a space, or something open
// elsewhere brought beside the pane in view. It was a space at once; the
// owner asked for "side by side..." there, where new things are made.
func NewSpaceMenu(x, y int) Menu {
	return Menu{Title: i18n.T("new"), X: x, Y: y, Items: []MenuItem{
		{Label: i18n.T("new space"), Action: MenuNewSpace},
		{Label: i18n.T("new agent..."), Action: MenuGroupAgent},
		{Label: i18n.T("side by side..."), Action: MenuSideBySide},
	}}
}

// menuPadding is the space either side of a label inside the border.
const menuPadding = 2

// Rect is where the menu is drawn, clamped to the screen.
//
// A menu that hangs off the bottom of the terminal loses exactly the items
// added last, which are the destructive ones, so it is moved rather than
// clipped.
func (m Menu) Rect(cols, rows int) Rect {
	width := runewidth.StringWidth(m.Title)
	for _, item := range m.Items {
		width = max(width, runewidth.StringWidth(item.Label))
	}
	r := Rect{
		Cols: min(width+2*menuPadding+2, cols),
		Rows: min(len(m.Items)+2, rows),
	}
	r.X = min(max(m.X, 0), max(cols-r.Cols, 0))
	r.Y = min(max(m.Y, 0), max(rows-r.Rows, 0))
	return r
}

// MenuItemAt returns the item under a point, and whether the point is inside
// the menu at all.
//
// The two answers are separate on purpose: a click inside the border but not
// on an item must not fall through to whatever is behind the menu, or the
// menu would close and act on the pane underneath in one gesture.
func MenuItemAt(m Menu, cols, rows, x, y int) (item MenuItem, onItem, inside bool) {
	r := m.Rect(cols, rows)
	if x < r.X || x >= r.X+r.Cols || y < r.Y || y >= r.Y+r.Rows {
		return MenuItem{}, false, false
	}
	i := y - r.Y - 1
	if i < 0 || i >= len(m.Items) {
		return MenuItem{}, false, true
	}
	return m.Items[i], true, true
}

// drawMenu paints the popup over whatever is behind it.
func drawMenu(dst *vt.Grid, m Menu, theme Theme) {
	if len(m.Items) == 0 {
		return
	}
	r := m.Rect(dst.Cols(), dst.Rows())

	for y := r.Y; y < r.Y+r.Rows; y++ {
		fill(dst, y, r.X, r.X+r.Cols, theme.Menu)
	}
	drawBox(dst, r, theme.MenuTitle)
	if m.Title != "" {
		writeString(dst, r.X+menuPadding, r.Y, " "+truncate(m.Title, r.Cols-4)+" ", theme.MenuTitle, r.X+r.Cols)
	}

	limit := r.X + r.Cols - 1
	for i, item := range m.Items {
		y := r.Y + 1 + i
		if y >= r.Y+r.Rows-1 {
			break
		}
		style := theme.Menu
		if i == m.Selected {
			// The whole row takes the mark, so it reads as a band rather than
			// as a word that changed weight. What the pointer is on has to be
			// obvious before the click, not after it.
			style = theme.MenuSelected
			fill(dst, y, r.X+1, limit, style)
		}
		writeString(dst, r.X+menuPadding, y, truncate(item.Label, r.Cols-2*menuPadding), style, limit)
	}
}

// PaneMenu is what a right-click on a pane offers.
//
// A pane running an agent also offers to hand its task to another agent.
func PaneMenu(pane uint64, x, y int, closable, agent bool) Menu {
	items := []MenuItem{
		{Label: i18n.T("split right"), Action: MenuSplitRight},
		{Label: i18n.T("split down"), Action: MenuSplitDown},
		{Label: i18n.T("side by side..."), Action: MenuSideBySide},
		{Label: i18n.T("zoom"), Action: MenuZoom},
		{Label: i18n.T("rename pane"), Action: MenuRenamePane},
		{Label: i18n.T("rename tab"), Action: MenuRename},
		{Label: i18n.T("files panel"), Action: MenuFiles},
	}
	if agent {
		items = append(items, MenuItem{Label: i18n.T("continue in..."), Action: MenuContinueIn})
	}
	if closable {
		// Only a pane that shares its tab: one alone has a tab of its own.
		items = append(items, MenuItem{Label: i18n.T("send to new tab"), Action: MenuSendToTab},
			MenuItem{Label: i18n.T("close pane"), Action: MenuClose})
	}
	return Menu{Title: i18n.T("pane"), Items: items, X: x, Y: y, Pane: pane}
}

// TabMenu is what a right-click on the tab bar offers.
func TabMenu(tab uint64, x, y int) Menu {
	return Menu{
		Title: i18n.T("tab"),
		Items: []MenuItem{
			{Label: i18n.T("new tab"), Action: MenuNewTab},
			{Label: i18n.T("rename"), Action: MenuRename},
			{Label: i18n.T("move left"), Action: MenuMoveBack},
			{Label: i18n.T("move right"), Action: MenuMoveOn},
			{Label: i18n.T("close tab"), Action: MenuClose},
		},
		X: x, Y: y, Tab: tab,
	}
}

// SpaceMenu is what a right-click on a space offers. groups says whether
// the session has any group yet: making one is always offered, where it
// can be seen, and moving into one only once there is one to move into.
func SpaceMenu(workspace uint64, groups bool, x, y int) Menu {
	items := []MenuItem{
		{Label: i18n.T("new space"), Action: MenuNewSpace},
		{Label: i18n.T("new tab"), Action: MenuNewTab},
		{Label: i18n.T("rename"), Action: MenuRename},
		{Label: i18n.T("new group..."), Action: MenuGroup},
	}
	if groups {
		items = append(items, MenuItem{Label: i18n.T("move to group..."), Action: MenuMoveToGroup})
	}
	return Menu{
		Title: i18n.T("space"),
		Items: append(items, []MenuItem{
			{Label: i18n.T("new worktree..."), Action: MenuNewWorktree},
			{Label: i18n.T("open worktree..."), Action: MenuOpenWorktree},
			{Label: i18n.T("remove worktree"), Action: MenuRemoveWorktree},
			{Label: i18n.T("move up"), Action: MenuMoveBack},
			{Label: i18n.T("move down"), Action: MenuMoveOn},
			{Label: i18n.T("close space"), Action: MenuClose},
		}...),
		X: x, Y: y, Workspace: workspace,
	}
}

// GroupPickMenu lists where a space can go: each group it is not in, a new
// one (also on the space menu itself), and out of the one it is in. Typing a name that already exists is
// how a space joined a group before, and it is easy to get one letter wrong
// and make a second group; picking it from a list is not.
func GroupPickMenu(workspace uint64, current string, groups []string, x, y int) Menu {
	var items []MenuItem
	for _, g := range groups {
		if g != current {
			items = append(items, MenuItem{Label: g, Action: MenuPickGroup, Arg: g})
		}
	}
	items = append(items, MenuItem{Label: i18n.T("new group..."), Action: MenuGroup})
	if current != "" {
		items = append(items, MenuItem{Label: i18n.T("remove from group"), Action: MenuPickGroup})
	}
	return Menu{Title: i18n.T("move to group"), Items: items, X: x, Y: y, Workspace: workspace}
}

// GroupMenu is what a right-click on a group heading offers.
//
// It acts on the group as a whole, which is the set of spaces naming it: there
// is no group record to rename, so renaming one moves every member.
//
// folder is the one the group's new spaces start in, shown as it is written
// on the status line, or empty when none is set: the item that sets it says
// which it is now, so finding out does not mean opening the prompt.
func GroupMenu(group string, folded bool, folder string, x, y int) Menu {
	fold := i18n.T("fold")
	if folded {
		fold = i18n.T("unfold")
	}
	items := []MenuItem{
		{Label: fold, Action: MenuFold},
		{Label: i18n.T("new space here"), Action: MenuNewSpace},
		{Label: i18n.T("new agent here..."), Action: MenuGroupAgent},
	}
	if folder == "" {
		items = append(items, MenuItem{Label: i18n.T("set folder..."), Action: MenuGroupDir})
	} else {
		items = append(items,
			MenuItem{Label: i18n.T("folder: ") + folder, Action: MenuGroupDir},
			MenuItem{Label: i18n.T("clear folder"), Action: MenuGroupDirClear})
	}
	items = append(items,
		MenuItem{Label: i18n.T("rename group"), Action: MenuRename},
		MenuItem{Label: i18n.T("delete group"), Action: MenuClose})
	return Menu{Title: i18n.T("group"), Items: items, X: x, Y: y, Group: group}
}

// AgentMenu is what a right-click on an agent row offers. It acts on the
// pane the agent is running in, which is the only thing there is to act on.
func AgentMenu(pane, tab, workspace uint64, x, y int) Menu {
	return Menu{
		Title: i18n.T("agent"),
		Items: []MenuItem{
			{Label: i18n.T("go to"), Action: MenuGoTo},
			{Label: i18n.T("continue in..."), Action: MenuContinueIn},
			{Label: i18n.T("rename tab"), Action: MenuRename},
			{Label: i18n.T("close pane"), Action: MenuClose},
		},
		X: x, Y: y, Pane: pane, Tab: tab, Workspace: workspace,
	}
}

// AgentChoice is an agent a menu offers to start: its catalog id, and the
// name it is shown by.
type AgentChoice struct {
	ID, Name string
	// Account is one of the agent's [[accounts]], by name; "" is the login
	// the agent has on its own.
	Account string
	// CanAddAccount is an agent that can be given a directory of its own,
	// and so another account.
	CanAddAccount bool
}

// AgentChoiceArg is what an agent menu's item carries, the agent and the
// account; ParseAgentChoiceArg reads it back.
func AgentChoiceArg(a AgentChoice) string {
	if a.Account == "" {
		return a.ID
	}
	return a.ID + "\x00" + a.Account
}

// ParseAgentChoiceArg is the agent and the account an item carries.
func ParseAgentChoiceArg(arg string) (id, account string) {
	id, account, _ = strings.Cut(arg, "\x00")
	return id, account
}

// GitHubAccount is one GitHub login the GitHub CLI holds.
type GitHubAccount struct {
	Login  string
	Active bool
}

// AgentAccounts is one agent's accounts, for the accounts menu.
type AgentAccounts struct {
	ID, Name string
	Accounts []string
	// Default is the account it starts on, "" for its own login.
	Default string
	// Orgs is what each login is, by account name ("" its own): the
	// organization it is logged in to, or that it is not. Unknown ones are
	// left out.
	Orgs map[string]string
}

// AccountsMenu is the status bar's accounts: the GitHub logins, the active
// one marked, a click making another active; and each agent's accounts,
// the one new agents and terminals start on marked, a click making another
// that. Each list ends in a way to add one.
func AccountsMenu(github []GitHubAccount, agents []AgentAccounts, x, y int) Menu {
	mark := func(on bool, label string) string {
		if on {
			return "● " + label
		}
		return "  " + label
	}
	items := []MenuItem{{Label: "GitHub"}}
	for _, a := range github {
		items = append(items, MenuItem{Label: mark(a.Active, a.Login), Action: MenuGitHubSwitch, Arg: a.Login})
	}
	if len(github) == 0 {
		items = append(items, MenuItem{Label: i18n.T("  not signed in")})
	}
	items = append(items, MenuItem{Label: i18n.T("  + sign in to another..."), Action: MenuGitHub})
	for _, ag := range agents {
		org := func(name string) string {
			if o := ag.Orgs[name]; o != "" {
				return " · " + o
			}
			return ""
		}
		items = append(items, MenuItem{Label: ag.Name})
		items = append(items, MenuItem{Label: mark(ag.Default == "", i18n.T("own login")+org("")), Action: MenuDefaultAccount, Arg: ag.ID})
		for _, acc := range ag.Accounts {
			arg := AgentChoiceArg(AgentChoice{ID: ag.ID, Account: acc})
			items = append(items,
				MenuItem{Label: mark(ag.Default == acc, acc+org(acc)), Action: MenuDefaultAccount, Arg: arg},
				MenuItem{Label: i18n.T("      rename ") + acc + "...", Action: MenuRenameAccount, Arg: arg},
				MenuItem{Label: i18n.T("      remove ") + acc + "...", Action: MenuRemoveAccount, Arg: arg})
		}
		items = append(items, MenuItem{Label: i18n.T("  + new account..."), Action: MenuAddAccount, Arg: ag.ID})
	}
	return Menu{Title: i18n.T("accounts"), Items: items, X: x, Y: y}
}

// GroupAgentMenu lists the agents that can be started in a group: each one
// starts in a new space of the group, in the group's folder.
func GroupAgentMenu(group string, agents []AgentChoice, x, y int) Menu {
	items := make([]MenuItem, 0, len(agents))
	for _, a := range agents {
		label := a.Name
		if a.Account != "" {
			label += " · " + a.Account
		}
		items = append(items, MenuItem{Label: label, Action: MenuGroupAgentStart, Arg: AgentChoiceArg(a)})
	}
	for _, a := range agents {
		if a.Account == "" && a.CanAddAccount {
			items = append(items, MenuItem{Label: i18n.T("+ account for ") + a.Name + "...", Action: MenuAddAccount, Arg: a.ID})
		}
	}
	title := i18n.T("start in ") + group
	if group == "" {
		title = i18n.T("new agent")
	}
	return Menu{Title: title, Items: items, X: x, Y: y, Group: group}
}

// ContinueMenu lists the agents a pane's task can be handed to — the same
// one too, which is a fresh conversation with the task's note.
func ContinueMenu(pane uint64, conversation string, agents []string, x, y int) Menu {
	items := make([]MenuItem, 0, len(agents))
	for _, a := range agents {
		items = append(items, MenuItem{Label: a, Action: MenuContinueWith, Arg: a})
	}
	return Menu{Title: i18n.T("continue in"), Items: items, X: x, Y: y, Pane: pane, Conversation: conversation}
}
