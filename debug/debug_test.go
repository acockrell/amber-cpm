package debug

import (
	"bufio"
	"net"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	z80pkg "github.com/acockrell/amber-z80"
	"github.com/acockrell/amber-cpm/memory"
)

// startEmu runs a tiny emulated loop on its own goroutine: a 3-byte
// program that increments (HL) forever — a spin loop with steady memory
// traffic. Returns the controller and a stop function.
func startEmu(t *testing.T) (*Controller, *memory.Memory, func()) {
	t.Helper()
	mem := memory.New()
	cpu := z80pkg.New(mem)
	c := NewController(cpu, mem)
	c.Install()

	// 0x0100: LD HL,0x4000 ; loop: INC (HL) ; JP loop
	prog := []byte{
		0x21, 0x00, 0x40, // LD HL,4000
		0x34,             // INC (HL)
		0xC3, 0x03, 0x01, // JP 0103
	}
	mem.Load(0x0100, prog)
	cpu.SP = 0xF000
	cpu.PC = 0x0100

	var stop atomic.Bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		for !stop.Load() {
			c.Gate()
			cpu.Step()
		}
	}()
	return c, mem, func() {
		// Resume in case a test left the CPU paused, else the emu
		// goroutine never re-checks the stop flag.
		_, _ = c.cmdResume()
		stop.Store(true)
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("emulator goroutine did not stop")
		}
	}
}

func TestRegsAndMem(t *testing.T) {
	c, mem, stop := startEmu(t)
	defer stop()

	out, err := c.cmdRegs()
	if err != nil {
		t.Fatalf("regs: %v", err)
	}
	if !strings.Contains(out, "PC=") || !strings.Contains(out, "SP=F000") {
		t.Errorf("regs output missing fields: %q", out)
	}

	mem.Write(0x0200, 0x41)
	out, err = c.cmdMem(0x0200, 16)
	if err != nil {
		t.Fatalf("mem: %v", err)
	}
	if !strings.Contains(out, "0200 41") || !strings.Contains(out, "|A") {
		t.Errorf("mem dump wrong: %q", out)
	}
}

func TestPauseStepResume(t *testing.T) {
	c, _, stop := startEmu(t)
	defer stop()

	out, err := c.cmdPause()
	if err != nil {
		t.Fatalf("pause: %v", err)
	}
	if !strings.Contains(out, "paused at PC=") {
		t.Errorf("pause output: %q", out)
	}

	// While paused, regs must answer (request served by the blocked gate)
	// and PC must hold still.
	r1, err := c.cmdRegs()
	if err != nil {
		t.Fatalf("regs while paused: %v", err)
	}
	r2, _ := c.cmdRegs()
	pc1 := r1[:strings.Index(r1, " ")]
	pc2 := r2[:strings.Index(r2, " ")]
	if pc1 != pc2 {
		t.Errorf("PC moved while paused: %s → %s", pc1, pc2)
	}

	if _, err := c.cmdStep(2); err != nil {
		t.Fatalf("step: %v", err)
	}
	// After the step budget drains the CPU re-pauses; regs still answers.
	time.Sleep(50 * time.Millisecond)
	if _, err := c.cmdRegs(); err != nil {
		t.Fatalf("regs after step: %v", err)
	}

	if out, err := c.cmdResume(); err != nil || out != "resumed" {
		t.Fatalf("resume: %q %v", out, err)
	}
}

func TestPCSampleFindsSpinLoop(t *testing.T) {
	c, _, stop := startEmu(t)
	defer stop()

	out, err := c.cmdPCSample(10_000)
	if err != nil {
		t.Fatalf("pcsample: %v", err)
	}
	// The loop body is 0x0103 (INC (HL)) and 0x0104 (JP) — the report
	// must rank loop addresses at the top.
	if !strings.Contains(out, "0103") && !strings.Contains(out, "0104") {
		t.Errorf("sample missed the spin loop: %q", out)
	}
}

func TestWatchCountsAccesses(t *testing.T) {
	c, _, stop := startEmu(t)
	defer stop()

	if _, err := c.cmdWatch(0x4000, 0x4000, "rw"); err != nil {
		t.Fatalf("watch: %v", err)
	}
	time.Sleep(50 * time.Millisecond) // let the loop hammer (HL)

	out, err := c.cmdWatches()
	if err != nil {
		t.Fatalf("watches: %v", err)
	}
	if !strings.Contains(out, "4000-4000") {
		t.Fatalf("watch missing: %q", out)
	}
	if strings.Contains(out, "reads=0 ") || strings.Contains(out, "writes=0 ") {
		t.Errorf("INC (HL) loop produced zero counts: %q", out)
	}
	if !strings.Contains(out, "last=4000") {
		t.Errorf("last address not recorded: %q", out)
	}

	if out, _ := c.cmdUnwatch(); out != "watches cleared" {
		t.Errorf("unwatch: %q", out)
	}
}

func TestSocketRoundTrip(t *testing.T) {
	c, _, stop := startEmu(t)
	defer stop()

	sock := filepath.Join(t.TempDir(), "amber.sock")
	closeSock, err := c.Serve(sock)
	if err != nil {
		t.Fatalf("serve: %v", err)
	}
	defer closeSock()

	conn, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	rd := bufio.NewReader(conn)

	send := func(cmd string) []string {
		if _, err := conn.Write([]byte(cmd + "\n")); err != nil {
			t.Fatalf("write %q: %v", cmd, err)
		}
		var lines []string
		for {
			conn.SetReadDeadline(time.Now().Add(5 * time.Second))
			line, err := rd.ReadString('\n')
			if err != nil {
				t.Fatalf("read after %q: %v", cmd, err)
			}
			line = strings.TrimRight(line, "\n")
			lines = append(lines, line)
			if line == "ok" || strings.HasPrefix(line, "err:") {
				return lines
			}
		}
	}

	out := send("regs")
	if out[len(out)-1] != "ok" || !strings.Contains(out[0], "PC=") {
		t.Errorf("regs over socket: %v", out)
	}
	out = send("mem 0100 8")
	if !strings.Contains(out[0], "0100 21 00 40 34") {
		t.Errorf("mem over socket: %v", out)
	}
	out = send("bogus")
	if !strings.HasPrefix(out[0], "err:") {
		t.Errorf("bad command not rejected: %v", out)
	}
	out = send("help")
	if out[len(out)-1] != "ok" {
		t.Errorf("help: %v", out)
	}
}
