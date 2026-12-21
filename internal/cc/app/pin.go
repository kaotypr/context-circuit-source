package app

import (
	"fmt"
	"os"
	"regexp"
	"strings"
)

// releasedVersion is a version an installer can fetch. A source build's
// 3.0.0-dev is not one, so it never says a pin is wrong.
var releasedVersion = regexp.MustCompile(`^\d+\.\d+\.\d+(-[a-z]+\.\d+)?$`)

// pin is the CLI version this workspace runs, from .context-circuit/CLI_VERSION.
func (c *ctx) pin() string {
	data, err := os.ReadFile(c.w.Path(".context-circuit", "CLI_VERSION"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

// notePin says when this is not the CLI the workspace pins. The launcher runs
// the pin, so only a CLI started another way gets here. The note names the
// pinned version as it is written, a release candidate included.
func (c *ctx) notePin(command string) {
	pin := c.pin()
	if pin == "" || pin == c.Version || !releasedVersion.MatchString(c.Version) || command == "upgrade" {
		return
	}
	fmt.Fprintf(c.Env.Err, "note: this workspace pins CLI %s but %s is running; run `sh .context-circuit/cli` from the workspace instead, which runs exactly %s\n", pin, c.Version, pin)
}
