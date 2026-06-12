package bdos

import "testing"

func newTestRouter() *InputRouter {
	return &InputRouter{
		rawCh:      make(chan byte, 16),
		ch:         make(chan byte, 256),
		operatorCh: make(chan struct{}, 4),
		menuCh:     make(chan struct{}, 4),
		eofCh:      make(chan struct{}),
	}
}

// Arrow CSI sequences must collapse to the Osborne's TeleVideo cursor
// codes (verified against the os1dias KB.COM keyboard test).
func TestRouterArrowTranslation(t *testing.T) {
	cases := []struct {
		fin  byte
		want byte
	}{
		{'A', 0x0B}, {'B', 0x0A}, {'C', 0x0C}, {'D', 0x08},
	}
	for _, c := range cases {
		r := newTestRouter()
		r.rawCh <- '['
		r.rawCh <- c.fin
		r.route(0x1B)
		if got := <-r.ch; got != c.want {
			t.Errorf("ESC [ %c → %#02x, want %#02x", c.fin, got, c.want)
		}
		select {
		case extra := <-r.ch:
			t.Errorf("ESC [ %c leaked extra byte %#02x", c.fin, extra)
		default:
		}
	}
}

// Non-arrow CSI passes through untouched (programs parse their own).
func TestRouterNonArrowCSIPassthrough(t *testing.T) {
	r := newTestRouter()
	r.rawCh <- '['
	r.rawCh <- 'H'
	r.route(0x1B)
	want := []byte{0x1B, '[', 'H'}
	for i, w := range want {
		if got := <-r.ch; got != w {
			t.Fatalf("byte %d = %#02x, want %#02x", i, got, w)
		}
	}
}

// A lone ESC (no follow-up within the window) still arrives.
func TestRouterLoneESC(t *testing.T) {
	r := newTestRouter()
	r.route(0x1B)
	if got := <-r.ch; got != 0x1B {
		t.Errorf("lone ESC → %#02x", got)
	}
}

// Alt+M (ESC M) still triggers the menu, not bytes.
func TestRouterAltMStillMenu(t *testing.T) {
	r := newTestRouter()
	r.rawCh <- 'M'
	r.route(0x1B)
	select {
	case <-r.menuCh:
	default:
		t.Error("ESC M did not signal the menu")
	}
}
