package interfaces

import (
	"context"
	"fmt"
	"regexp"
	"strconv"

	"github.com/biptec/opnsense-go/pkg/opnsense"
)

// Upstream OPNsense's interface assignment API (the NetworkInterface model)
// took its current shape in 26.7.6: type4, CIDR addresses, option-list
// gateways. This resource reads that shape, but its writes still send the
// older one, and none of them has been tested against 26.7.6+ (the cjdd10
// fork has no test VM; change document 0008). A wrong payload on wan or lan
// can cut the firewall off, so on 26.7.6+ every create, update and delete is
// refused, at plan time where possible. Lift this once writes are tested.
var assignmentUpstreamAPIVersion = [3]int{26, 7, 6}

const assignmentWritesRefusedSummary = "Interface Assignment Writes Not Supported on This OPNsense"

var opnsenseVersionPattern = regexp.MustCompile(`^(\d+)\.(\d+)(?:\.(\d+))?`)

// parseOPNsenseVersion reads "26.7.9", "26.7.9_2" or "26.7" (a missing patch
// is 0).
func parseOPNsenseVersion(s string) ([3]int, bool) {
	m := opnsenseVersionPattern.FindStringSubmatch(s)
	if m == nil {
		return [3]int{}, false
	}
	var v [3]int
	for i := 1; i <= 3; i++ {
		if m[i] == "" {
			continue
		}
		n, err := strconv.Atoi(m[i])
		if err != nil {
			return [3]int{}, false
		}
		v[i-1] = n
	}
	return v, true
}

func versionAtLeast(v, min [3]int) bool {
	for i := 0; i < 3; i++ {
		if v[i] != min[i] {
			return v[i] > min[i]
		}
	}
	return true
}

// assignmentWriteRefusal returns why writes must be refused on this
// OPNsense, or "" when they're allowed. It fails closed: a version it can't
// read refuses too.
func assignmentWriteRefusal(ctx context.Context, client opnsense.Client) string {
	info, err := client.Core().FirmwareInfo(ctx)
	if err != nil {
		return fmt.Sprintf("The OPNsense version couldn't be read (%s), so interface assignment writes are refused.", err)
	}
	return assignmentWriteRefusalForVersion(info.ProductVersion)
}

func assignmentWriteRefusalForVersion(productVersion string) string {
	v, ok := parseOPNsenseVersion(productVersion)
	if !ok {
		return fmt.Sprintf("The OPNsense version %q couldn't be parsed, so interface assignment writes are refused.", productVersion)
	}
	if !versionAtLeast(v, assignmentUpstreamAPIVersion) {
		return ""
	}
	return fmt.Sprintf("OPNsense %s uses the upstream interface assignment API (26.7.6 and later). This provider reads it, "+
		"but creating, changing or deleting assignments on it hasn't been tested, and a wrong write can cut off access to the "+
		"firewall. Make the change in the OPNsense UI (Interfaces → Assignments, or the interface's page), then align the "+
		"configuration so the plan shows no changes.", productVersion)
}
