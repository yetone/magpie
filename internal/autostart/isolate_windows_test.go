package autostart

import (
	"fmt"
	"os"
)

// testRoot is the HKCU key the tests keep their Run value and Task
// Manager's marker under, one of the process's own, so no test ever writes
// the user's real Run key (which Windows starts at sign-in).
var testRoot = fmt.Sprintf(`Software\magpie-autostart-test-%d`, os.Getpid())

func keepToTheSandbox() {
	runKey = testRoot + `\Run`
	approvedKey = testRoot + `\StartupApproved\Run`
}
