package cli

import (
	"fmt"
	"sync"
	"time"

	"golang.org/x/term"
)

// progressInterval is how often a live progress line is redrawn.
const progressInterval = 100 * time.Millisecond

// progressLine is one line of progress on stderr while a long step of a
// session's end runs. On a terminal it is a spinner and its text, drawn
// again in place every progressInterval; elsewhere each stage prints one
// plain line when it starts. While it is drawn it is the one writer of
// stderr: Say clears it, prints above it and draws it again.
//
// @decision(DL-244)
type progressLine struct {
	env  *Env
	live bool

	mu     sync.Mutex
	label  string
	detail string
	frame  int
	shown  bool
	quit   chan struct{}
	wg     sync.WaitGroup
}

// progress starts a progress line for env, live only on a terminal and
// without --plain.
//
// @decision(DL-244)
func (e *Env) progress() *progressLine {
	p := &progressLine{env: e, live: e.stderrIsTerminal() && !e.NoLaunchView && e.Environ.Getenv("TERM") != "dumb"}
	e.activeProgress = p
	return p
}

// Stage starts a step: label, then plain-mode's own line for it.
func (p *progressLine) Stage(label, plainLine string) {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.label, p.detail = label, ""
	p.mu.Unlock()
	if !p.live {
		if plainLine != "" {
			_, _ = fmt.Fprintln(p.env.Err, plainLine)
		}
		return
	}
	p.start()
	p.draw()
}

// Detail is the part of the line after the label, such as how much has
// arrived. Off a terminal it is not printed.
func (p *progressLine) Detail(detail string) {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.detail = detail
	p.mu.Unlock()
}

// Say prints a line above the progress line.
func (p *progressLine) Say(line string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.live && p.shown {
		_, _ = fmt.Fprint(p.env.Err, "\r\x1b[K")
	}
	_, _ = fmt.Fprintln(p.env.Err, line)
	if p.live && p.label != "" {
		p.render()
	}
}

// Clear ends the current stage and erases its line, so its outcome is
// printed where it was.
func (p *progressLine) Clear() {
	if p == nil {
		return
	}
	p.stop()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.live && p.shown {
		_, _ = fmt.Fprint(p.env.Err, "\r\x1b[K")
	}
	p.shown, p.label, p.detail = false, "", ""
}

// Close ends the line for good.
func (p *progressLine) Close() {
	if p == nil {
		return
	}
	p.Clear()
	if p.env.activeProgress == p {
		p.env.activeProgress = nil
	}
}

func (p *progressLine) start() {
	p.mu.Lock()
	running := p.quit != nil
	if !running {
		p.quit = make(chan struct{})
	}
	quit := p.quit
	p.mu.Unlock()
	if running {
		return
	}
	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		tick := time.NewTicker(progressInterval)
		defer tick.Stop()
		for {
			select {
			case <-tick.C:
				p.draw()
			case <-quit:
				return
			}
		}
	}()
}

func (p *progressLine) stop() {
	p.mu.Lock()
	quit := p.quit
	p.quit = nil
	p.mu.Unlock()
	if quit != nil {
		close(quit)
		p.wg.Wait()
	}
}

func (p *progressLine) draw() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.label == "" {
		return
	}
	p.frame++
	p.render()
}

// render draws the line; the caller holds mu.
func (p *progressLine) render() {
	text := spinnerFrames[p.frame%len(spinnerFrames)] + " " + initText(p.label)
	if p.detail != "" {
		text += " · " + initText(p.detail)
	}
	// One row less than the terminal, so the line never wraps and the
	// erase always reaches all of it.
	_, _ = fmt.Fprint(p.env.Err, "\r\x1b[K"+clipRunes(text, p.width()-1))
	p.shown = true
}

// width is the terminal's width, or initWidth when it cannot be read.
func (p *progressLine) width() int {
	if f, ok := p.env.Err.(interface{ Fd() uintptr }); ok {
		if w, _, err := term.GetSize(int(f.Fd())); err == nil && w > 1 {
			return w
		}
	}
	return initWidth
}

// sayLine prints a line on stderr above any progress line being drawn.
//
// @decision(DL-244)
func (e *Env) sayLine(line string) {
	if e.activeProgress != nil {
		e.activeProgress.Say(line)
		return
	}
	_, _ = fmt.Fprintln(e.Err, line)
}
