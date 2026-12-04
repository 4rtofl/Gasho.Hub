// Package hublog writes gasho-hub's log: a line each on standard error, as the TypeScript and Rust gasho-hub write
// it. The service (systemd, launchd) adds the time.
package hublog

import (
	"fmt"
	"os"
)

// Log writes a line of the log.
func Log(line string) {
	fmt.Fprintf(os.Stderr, "[gasho-hub] %s\n", line)
}

// Logf writes a line of the log, formatted as fmt.Sprintf formats it.
func Logf(format string, args ...any) {
	Log(fmt.Sprintf(format, args...))
}
