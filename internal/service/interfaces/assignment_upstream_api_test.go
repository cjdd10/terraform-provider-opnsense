package interfaces

import (
	"strings"
	"testing"

	"github.com/biptec/opnsense-go/pkg/api"
	apiinterfaces "github.com/biptec/opnsense-go/pkg/interfaces"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestAssignmentWriteRefusalByVersion(t *testing.T) {
	for version, refused := range map[string]bool{
		"26.7.9_3": true, "26.7.6": true, "26.7.10": true, "27.1": true,
		"26.7.5": false, "26.7.1": false, "26.1.4": false,
		"": true, "garbage": true, // fail closed
	} {
		got := assignmentWriteRefusalForVersion(version) != ""
		if got != refused {
			t.Errorf("version %q refused = %v, want %v", version, got, refused)
		}
	}
	if msg := assignmentWriteRefusalForVersion("26.7.9_3"); !strings.Contains(msg, "26.7.9_3") || !strings.Contains(msg, "UI") {
		t.Errorf("refusal message should name the version and the UI: %q", msg)
	}
}

func TestAssignmentModeMapping(t *testing.T) {
	for _, tc := range []struct{ primary, fallback, want string }{
		{"staticv4", "", "static"}, {"dhcp", "", "dhcp"}, {"", "", "none"},
		{"", "static", "static"}, {"staticv6", "", "static"}, {"track6", "", "track6"}, {"pppoe", "", "pppoe"},
	} {
		if got := assignmentMode(tc.primary, tc.fallback); got != tc.want {
			t.Errorf("assignmentMode(%q, %q) = %q, want %q", tc.primary, tc.fallback, got, tc.want)
		}
	}
}

func TestAssignmentAddressAndPDLength(t *testing.T) {
	if a, p := splitAssignmentAddress("192.0.2.1/24", ""); a != "192.0.2.1" || p != "24" {
		t.Errorf("CIDR split = %q, %q", a, p)
	}
	if a, p := splitAssignmentAddress("192.0.2.1", "24"); a != "192.0.2.1" || p != "24" {
		t.Errorf("legacy pair = %q, %q", a, p)
	}
	for in, want := range map[string]int64{"0": 64, "8": 56, "16": 48, "56": 56, "64": 64} {
		if got := assignmentIAPDLength(in); got.IsNull() || got.ValueInt64() != want {
			t.Errorf("ia-pd-len %q = %v, want %d", in, got, want)
		}
	}
	if got := assignmentIAPDLength("none"); !got.IsNull() {
		t.Errorf("ia-pd-len none = %v, want null", got)
	}
	if got := joinNonEmpty([]string{"", "192.0.2.9", "192.0.2.8"}); got != "192.0.2.9,192.0.2.8" {
		t.Errorf("joinNonEmpty = %q", got)
	}
}

// A 26.7.6+-shaped assignment reads into the same model the older shape
// does.
func TestAssignmentReadsUpstreamShape(t *testing.T) {
	got := convertAssignmentStructToResourceSchema(&apiinterfaces.Assignment{
		Identifier: "lan", Description: "LAN", Device: api.SelectedMap("igb1"), Enabled: "1", Lock: "1",
		IPv4Type4: api.SelectedMap("staticv4"), IPv4Address: "192.0.2.1/24", DHCPRejectFrom: api.SelectedMapList{""},
		IPv6Mode: api.SelectedMap("track6"), Track6Interface: api.SelectedMap("wan"), Track6PrefixID: "0x0",
		DHCP6IAPDLength: api.SelectedMap("0"),
	}, "lan", types.BoolValue(false))
	if got.IPv4.Mode.ValueString() != "static" || got.IPv4.Address.ValueString() != "192.0.2.1" || got.IPv4.Prefix.ValueInt64() != 24 {
		t.Errorf("ipv4 = %+v", got.IPv4)
	}
	if !got.IPv4.RejectFrom.IsNull() || !got.IPv4.Gateway.IsNull() {
		t.Errorf("empty option lists should read as null: %+v", got.IPv4)
	}
	if got.IPv6.Mode.ValueString() != "track6" || got.IPv6.TrackInterface.ValueString() != "wan" || got.IPv6.TrackPrefixID.ValueInt64() != 0 || got.IPv6.IAPDLength.ValueInt64() != 64 {
		t.Errorf("ipv6 = %+v", got.IPv6)
	}
}
