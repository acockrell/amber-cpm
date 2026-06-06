package bdos

import (
	"os"

	"golang.org/x/term"
)

// InputRouter reads stdin in a background goroutine and routes bytes to CP/M
// or to the operator console signal channel.
// Ctrl+\ (0x1C) is intercepted and never forwarded to CP/M.
type InputRouter struct {
	rawState         *term.State
	ch               chan byte
	operatorCh       chan struct{}
	eofCh            chan struct{}
	operatorCallback func()
}

// SetOperatorCallback registers a function to call when Ctrl+\ is detected
// during a blocking ReadByte. The callback runs synchronously on the calling
// goroutine (not the reader goroutine).
func (r *InputRouter) SetOperatorCallback(fn func()) { r.operatorCallback = fn }

// NewInputRouter puts stdin into raw mode and starts the reader goroutine.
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
		ch:         make(chan byte, 256),
		operatorCh: make(chan struct{}, 4),
		eofCh:      make(chan struct{}),
	}
	go r.readLoop()
	return r, nil
}

func (r *InputRouter) readLoop() {
	buf := [1]byte{}
	for {
		n, err := os.Stdin.Read(buf[:])
		if n > 0 {
			b := buf[0]
			if b == 0x1C { // Ctrl+\
				select {
				case r.operatorCh <- struct{}{}:
				default:
				}
			} else {
				r.ch <- b
			}
		}
		if err != nil {
			close(r.eofCh)
			return
		}
	}
}

// ReadByte blocks until a byte is available from stdin.
// If Ctrl+\ is pressed during the wait, the registered operator callback is
// invoked synchronously and ReadByte continues waiting for a normal byte.
func (r *InputRouter) ReadByte() byte {
	for {
		select {
		case b := <-r.ch:
			return b
		case <-r.operatorCh:
			if r.operatorCallback != nil {
				r.operatorCallback()
			}
			// loop: keep waiting for a real byte
		case <-r.eofCh:
			stdinEOF = true
			return 0
		}
	}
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

// Bytes returns the raw byte channel (for splash screen keypress detection).
func (r *InputRouter) Bytes() <-chan byte { return r.ch }

// Close restores the terminal to its original state.
func (r *InputRouter) Close() {
	if r.rawState != nil {
		term.Restore(int(os.Stdin.Fd()), r.rawState)
	}
}
