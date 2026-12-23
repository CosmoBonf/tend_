package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// The frames `tend desktop-bridge` speaks; see cmd/tend/desktopbridge.go.
const (
	frameInput   = 'i'
	frameRequest = 'q'
	frameOutput  = 'o'
	frameAnswer  = 'a'
	frameEvent   = 'e'
	frameExit    = 'x'
)

// bridge is one running `tend desktop-bridge`.
type bridge struct {
	ctx  context.Context
	cmd  *exec.Cmd
	in   io.WriteCloser
	wmu  sync.Mutex
	seq  atomic.Uint32
	once sync.Once

	pmu     sync.Mutex
	pending map[uint32]chan answer

	out chan paneScreen
}

// paneScreen is one pane's screen, as the bridge sends it: whole.
type paneScreen struct {
	pane uint32
	data []byte
}

type answer struct {
	Result json.RawMessage `json:"result"`
	Error  string          `json:"error"`
}

func startBridge(ctx context.Context, session string) (*bridge, error) {
	cmd, err := bridgeCommand(session)
	if err != nil {
		return nil, err
	}
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("starting tend: %w", err)
	}
	b := &bridge{ctx: ctx, cmd: cmd, in: in, pending: map[uint32]chan answer{}, out: make(chan paneScreen, 256)}
	go b.flushOutput()
	go b.readFrames(stdout)
	go func() {
		// What tend says when it cannot start — no session server, an old
		// tend with no desktop-bridge — is shown, not lost.
		sc := bufio.NewScanner(stderr)
		for sc.Scan() {
			wruntime.EventsEmit(ctx, "bridge-stderr", sc.Text())
		}
	}()
	return b, nil
}

// flushOutput hands the panes' screens to the page at most every few
// milliseconds, the last of each pane only: a screen is whole, so one that
// a newer replaced before it was drawn need not be drawn at all, and an
// agent redrawing many times a second costs the page one screen a frame.
func (b *bridge) flushOutput() {
	latest := map[uint32][]byte{}
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	armed := false
	emit := func() {
		if len(latest) == 0 {
			return
		}
		out := make(map[string]string, len(latest))
		for pane, data := range latest {
			out[strconv.FormatUint(uint64(pane), 10)] = base64.StdEncoding.EncodeToString(data)
		}
		clear(latest)
		wruntime.EventsEmit(b.ctx, "panes", out)
	}
	for {
		select {
		case s, ok := <-b.out:
			if !ok {
				emit()
				return
			}
			latest[s.pane] = s.data
			if !armed {
				timer.Reset(8 * time.Millisecond)
				armed = true
			}
		case <-timer.C:
			armed = false
			emit()
		}
	}
}

// desktopMagic comes before the bridge's first frame; what comes before it
// is a login shell's chatter, and is passed on as the bridge's stderr is.
const desktopMagic = "\x00tend-desktop-" + desktopProtocol + "\n"

// desktopProtocol is the version of what the window and the bridge say;
// see cmd/tend/desktopbridge.go.
const desktopProtocol = "2"

// oldDesktopMagic is the first desktop's bridge, which drew tend's whole
// client: inside WSL there is no other tend to fall back on, and the person
// is told to update the one there.
const oldDesktopMagic = "\x00tend-desktop-1\n"

func (b *bridge) readFrames(r io.Reader) {
	in := bufio.NewReaderSize(r, 256<<10)
	var head [9]byte
	exited := false
	var before []byte
	for {
		c, err := in.ReadByte()
		if err != nil {
			in = nil
			break
		}
		before = append(before, c)
		if bytes.HasSuffix(before, []byte(desktopMagic)) {
			if chatter := strings.TrimSpace(string(before[:len(before)-len(desktopMagic)])); chatter != "" {
				wruntime.EventsEmit(b.ctx, "bridge-stderr", chatter)
			}
			break
		}
		if bytes.HasSuffix(before, []byte(oldDesktopMagic)) {
			wruntime.EventsEmit(b.ctx, "bridge-stderr", "the tend this window runs is older than the window: update it (tend update) and open the window again")
			in = nil
			break
		}
		if len(before) > 1<<20 {
			in = nil
			break
		}
	}
	for in != nil {
		if _, err := io.ReadFull(in, head[:]); err != nil {
			break
		}
		id := binary.BigEndian.Uint32(head[1:5])
		payload := make([]byte, binary.BigEndian.Uint32(head[5:9]))
		if _, err := io.ReadFull(in, payload); err != nil {
			break
		}
		switch head[0] {
		case frameOutput:
			if !exited {
				b.out <- paneScreen{pane: id, data: payload}
			}
		case frameAnswer:
			var a answer
			if err := json.Unmarshal(payload, &a); err != nil {
				a.Error = err.Error()
			}
			b.pmu.Lock()
			ch := b.pending[id]
			delete(b.pending, id)
			b.pmu.Unlock()
			if ch != nil {
				ch <- a
			}
		case frameEvent:
			wruntime.EventsEmit(b.ctx, "bridge", string(payload))
		case frameExit:
			if exited {
				continue
			}
			exited = true
			code, _ := strconv.Atoi(string(payload))
			close(b.out)
			wruntime.EventsEmit(b.ctx, "exit", code)
		}
	}
	b.failPending()
	if !exited {
		close(b.out)
		wruntime.EventsEmit(b.ctx, "exit", -1)
	}
	_ = b.cmd.Wait()
}

func (b *bridge) failPending() {
	b.pmu.Lock()
	defer b.pmu.Unlock()
	for id, ch := range b.pending {
		ch <- answer{Error: "tend went away"}
		delete(b.pending, id)
	}
}

func (b *bridge) write(kind byte, id uint32, payload []byte) error {
	var head [9]byte
	head[0] = kind
	binary.BigEndian.PutUint32(head[1:5], id)
	binary.BigEndian.PutUint32(head[5:9], uint32(len(payload)))
	b.wmu.Lock()
	defer b.wmu.Unlock()
	if _, err := b.in.Write(head[:]); err != nil {
		return err
	}
	_, err := b.in.Write(payload)
	return err
}

// request asks the bridge something and waits for its answer. Reading a
// large file over WSL takes a while; a bridge that never answers does not
// hold the page for ever.
func (b *bridge) request(req map[string]any) (json.RawMessage, error) {
	raw, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	id := b.seq.Add(1)
	ch := make(chan answer, 1)
	b.pmu.Lock()
	b.pending[id] = ch
	b.pmu.Unlock()
	if err := b.write(frameRequest, id, raw); err != nil {
		return nil, err
	}
	select {
	case a := <-ch:
		if a.Error != "" {
			return nil, errors.New(a.Error)
		}
		return a.Result, nil
	case <-time.After(60 * time.Second):
		b.pmu.Lock()
		delete(b.pending, id)
		b.pmu.Unlock()
		return nil, errors.New("tend did not answer")
	}
}

// close ends the bridge as closing a terminal ends a client: the session
// goes on in its server.
func (b *bridge) close() {
	b.once.Do(func() {
		_ = b.in.Close()
		go func() {
			time.Sleep(2 * time.Second)
			if b.cmd.ProcessState == nil && b.cmd.Process != nil {
				_ = b.cmd.Process.Kill()
			}
		}()
	})
}
