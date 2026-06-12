package bdos

import (
	"os"
	"time"

	"golang.org/x/term"
)

// InputRouter reads stdin in background goroutines and routes bytes to CP/M
// or to the operator/menu signal channels.
// Ctrl+\ (0x1C) and Alt+M (ESC M) are intercepted and never forwarded to CP/M.
//
// Architecture: two goroutines.
//   stdinReader — sole reader of os.Stdin, sends raw bytes to rawCh.
//   dispatcher  — reads rawCh, does ESC timeout logic, fills ch/operatorCh/menuCh.
//
// This avoids the goroutine-leak race in the single-goroutine+spawn design.
type InputRouter struct {
	rawState         *term.State
	rawCh            chan byte
	ch               chan byte
	operatorCh       chan struct{}
	menuCh           chan struct{}
	eofCh            chan struct{}
	operatorCallback func()
	menuCallback     func()
}

// SetOperatorCallback registers a function to call when Ctrl+\ is detected
// during a blocking ReadByte. The callback runs synchronously on the calling
// goroutine (not the reader goroutine).
func (r *InputRouter) SetOperatorCallback(fn func()) { r.operatorCallback = fn }

// SetMenuCallback registers a function to call when Alt+M is detected.
// The callback runs synchronously on the calling goroutine.
func (r *InputRouter) SetMenuCallback(fn func()) { r.menuCallback = fn }

// NewInputRouter puts stdin into raw mode and starts the reader goroutines.
// Returns (nil, nil) if stdin is not a TTY.
func NewInputRouter() (*InputRouter, error) {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return nil, nil
	}
	state, err := term.MakeRaw(int(os.Stdin.Fd()))
	if err != nil {
		return nil, err
	}
	r := &InputRouter{
		rawState:   state,
		rawCh:      make(chan byte, 16),
		ch:         make(chan byte, 256),
		operatorCh: make(chan struct{}, 4),
		menuCh:     make(chan struct{}, 4),
		eofCh:      make(chan struct{}),
	}
	go r.stdinReader()
	go r.dispatcher()
	return r, nil
}

// stdinReader is the SOLE goroutine that reads os.Stdin.
// It sends each byte to rawCh and closes eofCh on error.
func (r *InputRouter) stdinReader() {
	buf := [1]byte{}
	for {
		n, err := os.Stdin.Read(buf[:])
		if n > 0 {
			r.rawCh <- buf[0]
		}
		if err != nil {
			close(r.eofCh)
			return
		}
	}
}

// dispatcher reads from rawCh and routes bytes:
//   - 0x1C (Ctrl+\) → menuCh  (primary menu trigger, works everywhere)
//   - 0x1B (ESC) followed by M/m within 50ms → menuCh (Alt+M, iTerm2 needs "Esc+" option)
//   - 0x1B followed by other or timeout → ch (ESC + byte)
//   - everything else → ch
func (r *InputRouter) dispatcher() {
	for {
		select {
		case b := <-r.rawCh:
			r.route(b)
		case <-r.eofCh:
			return
		}
	}
}

// CheckMenu returns true (and drains the signal) if the menu key was pressed.
func (r *InputRouter) CheckMenu() bool {
	select {
	case <-r.menuCh:
		return true
	default:
		return false
	}
}

func (r *InputRouter) route(b byte) {
	switch b {
	case 0x1C: // Ctrl+\ — primary menu trigger
		select {
		case r.menuCh <- struct{}{}:
		default:
		}
	case 0x1B: // ESC — peek for Alt+M or an arrow-key CSI within 50ms
		timer := time.NewTimer(50 * time.Millisecond)
		select {
		case next := <-r.rawCh:
			timer.Stop()
			switch {
			case next == 'M' || next == 'm':
				select {
				case r.menuCh <- struct{}{}:
				default:
				}
			case next == '[':
				// Host arrow keys arrive as ESC [ A/B/C/D. A real
				// Osborne's arrow keys deliver TeleVideo cursor codes
				// through CONIN (verified against the os1dias KB.COM
				// keyboard test): up=^K, down=^J, right=^L, left=^H.
				timer2 := time.NewTimer(50 * time.Millisecond)
				select {
				case fin := <-r.rawCh:
					timer2.Stop()
					switch fin {
					case 'A':
						r.ch <- 0x0B // up
					case 'B':
						r.ch <- 0x0A // down
					case 'C':
						r.ch <- 0x0C // right
					case 'D':
						r.ch <- 0x08 // left
					default:
						r.ch <- 0x1B
						r.ch <- '['
						r.ch <- fin
					}
				case <-timer2.C:
					r.ch <- 0x1B
					r.ch <- '['
				}
			default:
				r.ch <- 0x1B
				r.ch <- next
			}
		case <-timer.C:
			r.ch <- 0x1B
		}
	default:
		r.ch <- b
	}
}

// NextByte blocks until a byte is available from stdin.
// If Ctrl+\ or Alt+M is pressed, the registered callback is invoked
// synchronously and NextByte continues waiting for a normal byte.
//
// Renamed from ReadByte to avoid colliding with io.ByteReader, whose
// interface signature is `ReadByte() (byte, error)` — go vet's
// stdmethods check flagged the mismatch.
func (r *InputRouter) NextByte() byte {
	for {
		select {
		case b := <-r.ch:
			return b
		case <-r.operatorCh:
			if r.operatorCallback != nil {
				r.operatorCallback()
			}
		case <-r.menuCh:
			if r.menuCallback != nil {
				r.menuCallback()
			}
		case <-r.eofCh:
			stdinEOF = true
			return 0
		}
	}
}

// InjectByte pushes a synthetic byte into the input stream as if typed.
// Used to unblock readLine after a menu action (e.g. Exit) sets quit.
func (r *InputRouter) InjectByte(b byte) {
	r.ch <- b
}

// PollByte returns (b, true) if a byte is immediately available, else (0, false).
func (r *InputRouter) PollByte() (byte, bool) {
	select {
	case b := <-r.ch:
		return b, true
	default:
		return 0, false
	}
}

// CheckOperator returns true (and drains the signal) if Ctrl+\ was pressed.
func (r *InputRouter) CheckOperator() bool {
	select {
	case <-r.operatorCh:
		return true
	default:
		return false
	}
}

// EOF returns the EOF channel, closed when stdin closes.
func (r *InputRouter) EOF() <-chan struct{} { return r.eofCh }

// Bytes returns the routed byte channel (for splash screen and menu input).
func (r *InputRouter) Bytes() <-chan byte { return r.ch }

// Close restores the terminal to its original state.
func (r *InputRouter) Close() {
	if r.rawState != nil {
		term.Restore(int(os.Stdin.Fd()), r.rawState)
	}
}
