package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/wailsapp/wails/v2/pkg/menu"
	"github.com/wailsapp/wails/v2/pkg/menu/keys"
	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// App is what the window's page calls into. Each exported method is bound
// to the page by Wails, as a function returning a promise.
type App struct {
	ctx context.Context

	mu     sync.Mutex
	bridge *bridge
	cdp    *cdpConn

	// dirty is whether the editor holds changes not saved, which closing
	// the window asks about first.
	dirty atomic.Bool
}

func newApp() *App {
	if dir, err := os.UserConfigDir(); err == nil {
		if lang, err := os.ReadFile(filepath.Join(dir, "tend-desktop", "language")); err == nil {
			language.Store(string(lang))
		}
	}
	return &App{}
}

func (a *App) startup(ctx context.Context) { a.ctx = ctx }

func (a *App) shutdown(context.Context) {
	a.mu.Lock()
	b, c := a.bridge, a.cdp
	a.mu.Unlock()
	if b != nil {
		b.close()
	}
	if c != nil {
		c.close()
	}
}

func (a *App) beforeClose(ctx context.Context) bool {
	if !a.dirty.Load() {
		return false
	}
	answer, err := wruntime.MessageDialog(ctx, wruntime.MessageDialogOptions{
		Type:          wruntime.QuestionDialog,
		Title:         "tend",
		Message:       a.say("There are files not saved. Close anyway?", "Há arquivos não salvos. Fechar assim mesmo?"),
		Buttons:       []string{a.say("Close", "Fechar"), a.say("Cancel", "Cancelar")},
		DefaultButton: a.say("Cancel", "Cancelar"),
	})
	return err == nil && answer != a.say("Close", "Fechar") && answer != "Yes"
}

// language is the page's, told by SetLanguage, for the few words the window
// says itself.
var language atomic.Value

func (a *App) say(en, pt string) string {
	if l, _ := language.Load().(string); l == "pt-BR" {
		return pt
	}
	return en
}

// SetLanguage tells the window the language the page shows, and the menu
// is drawn again in it.
func (a *App) SetLanguage(lang string) {
	if old, _ := language.Load().(string); old == lang {
		return
	}
	language.Store(lang)
	// Kept for the next start, so the menu is drawn in it from the first
	// moment: on Linux a menu cannot be changed once the window is up.
	if dir, err := os.UserConfigDir(); err == nil {
		_ = os.MkdirAll(filepath.Join(dir, "tend-desktop"), 0o700)
		_ = os.WriteFile(filepath.Join(dir, "tend-desktop", "language"), []byte(lang), 0o600)
	}
	if a.ctx != nil {
		wruntime.MenuSetApplicationMenu(a.ctx, a.menu())
		wruntime.MenuUpdateApplicationMenu(a.ctx)
	}
}

// SetDirty says whether the editor has changes not saved.
func (a *App) SetDirty(dirty bool) { a.dirty.Store(dirty) }

// Platform is the operating system the window runs on.
func (a *App) Platform() string { return runtime.GOOS }

// Version is this build's.
func (a *App) Version() string { return version }

// Start runs the bridge, the window's client of the session. A bridge
// already running is ended first: Start is also how the page reconnects.
func (a *App) Start(session string) error {
	a.mu.Lock()
	old := a.bridge
	a.bridge = nil
	a.mu.Unlock()
	if old != nil {
		old.close()
	}
	b, err := startBridge(a.ctx, session)
	if err != nil {
		return err
	}
	a.mu.Lock()
	a.bridge = b
	a.mu.Unlock()
	return nil
}

func (a *App) current() (*bridge, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.bridge == nil {
		return nil, errors.New("not connected to tend")
	}
	return a.bridge, nil
}

// Input is what was typed in a pane's terminal, or its mouse, for that pane.
func (a *App) Input(pane int, data string) {
	if b, err := a.current(); err == nil && pane > 0 {
		_ = b.write(frameInput, uint32(pane), []byte(data))
	}
}

// Call asks the session's server something, as tend's own client does: the
// snapshot, a pane's subscription or size, a split.
func (a *App) Call(method string, params any) (json.RawMessage, error) {
	b, err := a.current()
	if err != nil {
		return nil, err
	}
	return b.request(map[string]any{"method": "call", "call": method, "params": params})
}

// Request asks the bridge for a file, a folder or a command (see
// desktopbridge.go in cmd/tend for what it answers).
func (a *App) Request(req map[string]any) (json.RawMessage, error) {
	b, err := a.current()
	if err != nil {
		return nil, err
	}
	return b.request(req)
}

// OpenURL opens a link in the person's browser.
func (a *App) OpenURL(url string) { wruntime.BrowserOpenURL(a.ctx, url) }

// Copy puts text on the clipboard: what tend copies (OSC 52) arrives here,
// since a page may not write the clipboard unasked.
func (a *App) Copy(text string) error {
	return wruntime.ClipboardSetText(a.ctx, text)
}

// Paste is the clipboard's text.
func (a *App) Paste() (string, error) { return wruntime.ClipboardGetText(a.ctx) }

func (a *App) menu() *menu.Menu {
	m := menu.NewMenu()
	if runtime.GOOS == "darwin" {
		m.Append(menu.AppMenu())
	}
	m.Append(menu.EditMenu())
	send := func(name string) func(*menu.CallbackData) {
		return func(*menu.CallbackData) { wruntime.EventsEmit(a.ctx, "menu", name) }
	}
	view := m.AddSubmenu(a.say("View", "Exibir"))
	view.AddText("Terminal", keys.Combo("1", keys.CmdOrCtrlKey, keys.ShiftKey), send("terminal"))
	view.AddText(a.say("New terminal", "Novo terminal"), keys.Combo("`", keys.CmdOrCtrlKey, keys.ShiftKey), send("new-terminal"))
	view.AddText("Editor", keys.Combo("2", keys.CmdOrCtrlKey, keys.ShiftKey), send("editor"))
	view.AddText(a.say("Inspector", "Inspecionar"), keys.Combo("i", keys.CmdOrCtrlKey, keys.OptionOrAltKey), send("inspector"))
	view.AddSeparator()
	view.AddText(a.say("Bigger", "Aumentar"), keys.CmdOrCtrl("="), send("zoom-in"))
	view.AddText(a.say("Smaller", "Diminuir"), keys.CmdOrCtrl("-"), send("zoom-out"))
	view.AddText(a.say("Actual size", "Tamanho normal"), keys.CmdOrCtrl("0"), send("zoom-reset"))
	file := m.AddSubmenu(a.say("File", "Arquivo"))
	file.AddText(a.say("Open file…", "Abrir arquivo…"), keys.CmdOrCtrl("o"), send("open"))
	file.AddText(a.say("Save", "Salvar"), keys.CmdOrCtrl("s"), send("save"))
	file.AddText(a.say("Close tab", "Fechar aba"), keys.CmdOrCtrl("w"), send("close-tab"))
	file.AddSeparator()
	// tend's settings screen, where macOS and VS Code keep it: cmd+,.
	file.AddText(a.say("Settings…", "Configurações…"), keys.CmdOrCtrl(","), send("settings"))
	if runtime.GOOS == "darwin" {
		m.Append(menu.WindowMenu())
	}
	return m
}

// Log writes what the page reports to the window's stderr: errors in the
// page would otherwise be seen by nobody, a window having no console.
func (a *App) Log(msg string) { println("page:", msg) }

// SelfTestDir is where the page's self-test finds its files, from
// TEND_DESKTOP_SELFTEST; empty, it does not run.
func (a *App) SelfTestDir() string { return os.Getenv("TEND_DESKTOP_SELFTEST") }
