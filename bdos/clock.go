package bdos

import (
	"time"

	"github.com/acockrell/amber-cpm/bios"
)

// UpdateSystemClock refreshes the date/time bytes in the Z80 system page
// (address 0x0058). Called at startup and before each program launch.
func (b *BDOS) UpdateSystemClock() {
	now := time.Now()
	days := cpmDays(now)
	bios.SetDateTime(b.mem, days, toBCD(now.Hour()), toBCD(now.Minute()), toBCD(now.Second()))
}
