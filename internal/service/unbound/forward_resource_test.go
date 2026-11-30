package unbound_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/biptec/terraform-provider-opnsense/internal/acctest"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccUnboundForwardResource(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.AccPreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccUnboundForwardResourceConfig("", "1.1.1.1", 53),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("opnsense_unbound_forward.test", "enabled", "true"),
					resource.TestCheckResourceAttr("opnsense_unbound_forward.test", "domain", ""),
					resource.TestCheckResourceAttr("opnsense_unbound_forward.test", "server_ip", "1.1.1.1"),
					resource.TestCheckResourceAttr("opnsense_unbound_forward.test", "server_port", "53"),
					resource.TestCheckResourceAttr("opnsense_unbound_forward.test", "type", "query"),
					resource.TestCheckResourceAttrSet("opnsense_unbound_forward.test", "id"),
				),
			},
			{
				ResourceName:      "opnsense_unbound_forward.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: testAccUnboundForwardResourceConfig("", "1.0.0.1", 53),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("opnsense_unbound_forward.test", "server_ip", "1.0.0.1"),
				),
			},
		},
	})
}

func TestAccUnboundForwardResource_DomainScoped(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.AccPreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccUnboundForwardResourceConfig("example.com", "192.168.1.53", 53),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("opnsense_unbound_forward.test", "domain", "example.com"),
					resource.TestCheckResourceAttr("opnsense_unbound_forward.test", "server_ip", "192.168.1.53"),
					resource.TestCheckResourceAttrSet("opnsense_unbound_forward.test", "id"),
				),
			},
			{
				ResourceName:      "opnsense_unbound_forward.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccUnboundForwardResource_DoT(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.AccPreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccUnboundForwardResourceConfigDoT("", "1.1.1.1", 853, "cloudflare-dns.com"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("opnsense_unbound_forward.test", "server_ip", "1.1.1.1"),
					resource.TestCheckResourceAttr("opnsense_unbound_forward.test", "server_port", "853"),
					resource.TestCheckResourceAttr("opnsense_unbound_forward.test", "type", "dot"),
					resource.TestCheckResourceAttr("opnsense_unbound_forward.test", "verify_cn", "cloudflare-dns.com"),
					resource.TestCheckResourceAttrSet("opnsense_unbound_forward.test", "id"),
				),
			},
			{
				ResourceName:      "opnsense_unbound_forward.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// Switching type in place: each step's update must go through the endpoint
// pair of the new type, or OPNsense keeps the old one and the post-apply
// plan isn't empty.
func TestAccUnboundForwardResource_TypeChange(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.AccPreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccUnboundForwardResourceConfig("", "1.1.1.1", 53),
				Check:  resource.TestCheckResourceAttr("opnsense_unbound_forward.test", "type", "query"),
			},
			{
				Config: testAccUnboundForwardResourceConfigDoT("", "1.1.1.1", 853, "cloudflare-dns.com"),
				Check:  resource.TestCheckResourceAttr("opnsense_unbound_forward.test", "type", "dot"),
			},
			{
				Config: testAccUnboundForwardResourceConfig("", "1.1.1.1", 53),
				Check:  resource.TestCheckResourceAttr("opnsense_unbound_forward.test", "type", "query"),
			},
		},
	})
}

// State written by browningluke/opnsense (which has `type`, schema version 0)
// must upgrade cleanly: that's how the homelab's DoT forwarders arrived.
// Runs through the provider's real protocol server, no OPNsense needed.
func TestUnboundForwardUpgradeStateFromBrowninglukeV0(t *testing.T) {
	ctx := context.Background()
	server, err := acctest.ProtoV6ProviderFactories[acctest.ProviderName]()
	if err != nil {
		t.Fatal(err)
	}
	schemas, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	schema := schemas.ResourceSchemas["opnsense_unbound_forward"]
	if schema == nil || schema.Version != 1 {
		t.Fatalf("opnsense_unbound_forward schema = %+v, want version 1", schema)
	}

	resp, err := server.UpgradeResourceState(ctx, &tfprotov6.UpgradeResourceStateRequest{
		TypeName: "opnsense_unbound_forward",
		Version:  0,
		RawState: &tfprotov6.RawState{JSON: []byte(`{"id":"test-uuid","enabled":true,"domain":"","type":"dot",` +
			`"server_ip":"1.1.1.1","server_port":853,"verify_cn":"cloudflare-dns.com"}`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range resp.Diagnostics {
		t.Errorf("diagnostic: %s: %s", d.Summary, d.Detail)
	}
	value, err := resp.UpgradedState.Unmarshal(schema.ValueType())
	if err != nil {
		t.Fatal(err)
	}
	var attrs map[string]tftypes.Value
	if err := value.As(&attrs); err != nil {
		t.Fatal(err)
	}
	if !attrs["type"].IsNull() {
		t.Errorf("type = %v, want null until Read", attrs["type"])
	}
	var serverIP string
	if err := attrs["server_ip"].As(&serverIP); err != nil || serverIP != "1.1.1.1" {
		t.Errorf("server_ip = %q (%v)", serverIP, err)
	}
}

func TestAccUnboundForwardResource_Disabled(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.AccPreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccUnboundForwardResourceConfigDisabled("", "1.1.1.1", 53),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("opnsense_unbound_forward.test", "enabled", "false"),
					resource.TestCheckResourceAttrSet("opnsense_unbound_forward.test", "id"),
				),
			},
			{
				ResourceName:      "opnsense_unbound_forward.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func testAccUnboundForwardResourceConfig(domain, serverIP string, serverPort int) string {
	return fmt.Sprintf(`
resource "opnsense_unbound_forward" "test" {
  domain      = %[1]q
  server_ip   = %[2]q
  server_port = %[3]d
}
`, domain, serverIP, serverPort)
}

func testAccUnboundForwardResourceConfigDoT(domain, serverIP string, serverPort int, verifyCN string) string {
	return fmt.Sprintf(`
resource "opnsense_unbound_forward" "test" {
  domain      = %[1]q
  type        = "dot"
  server_ip   = %[2]q
  server_port = %[3]d
  verify_cn   = %[4]q
}
`, domain, serverIP, serverPort, verifyCN)
}

func testAccUnboundForwardResourceConfigDisabled(domain, serverIP string, serverPort int) string {
	return fmt.Sprintf(`
resource "opnsense_unbound_forward" "test" {
  enabled     = false
  domain      = %[1]q
  server_ip   = %[2]q
  server_port = %[3]d
}
`, domain, serverIP, serverPort)
}
