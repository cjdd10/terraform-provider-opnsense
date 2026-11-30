package acmeclient

import (
	"context"
	"testing"

	"github.com/biptec/opnsense-go/pkg/api"
	apiacme "github.com/biptec/opnsense-go/pkg/acmeclient"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestCloudflareTokenIsWriteOnly(t *testing.T) {
	s := validationResourceSchema()
	if s.Version != 1 {
		t.Fatalf("validation schema version = %d, want 1", s.Version)
	}
	attr, ok := s.Attributes["dns_cf_token"]
	if !ok {
		t.Fatal("dns_cf_token attribute missing")
	}
	if !attr.IsSensitive() || !attr.IsWriteOnly() || attr.IsComputed() {
		t.Fatal("dns_cf_token must be sensitive, write-only, and non-computed")
	}
	for _, name := range []string{"dns_nsupdate_server", "dns_nsupdate_zone"} {
		if s.Attributes[name].IsRequired() {
			t.Errorf("%s must be optional now that dns_cf exists", name)
		}
	}
}

func stringValidatorAccepts(t *testing.T, v []validator.String, value string) bool {
	t.Helper()
	resp := &validator.StringResponse{}
	for _, one := range v {
		one.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, resp)
	}
	return !resp.Diagnostics.HasError()
}

func TestDNSServiceAndActionTypeValues(t *testing.T) {
	service := validationResourceSchema().Attributes["dns_service"].(interface {
		StringValidators() []validator.String
	}).StringValidators()
	for value, want := range map[string]bool{"dns_nsupdate": true, "dns_cf": true, "dns_gandi_livedns": false} {
		if got := stringValidatorAccepts(t, service, value); got != want {
			t.Errorf("dns_service %q accepted = %v, want %v", value, got, want)
		}
	}
	action := actionResourceSchema().Attributes["type"].(interface {
		StringValidators() []validator.String
	}).StringValidators()
	for value, want := range map[string]bool{
		"configd_restart_gui": true, "configd_restart_haproxy": true, "configd_restart_nginx": true, "configd_reload_caddy": true,
		"configd_upload_sftp": false, "configd_generic": false,
	} {
		if got := stringValidatorAccepts(t, action, value); got != want {
			t.Errorf("action type %q accepted = %v, want %v", value, got, want)
		}
	}
}

func TestValidationCloudflareConversionKeepsTokenOutOfState(t *testing.T) {
	plan := &validationResourceModel{
		Enabled: types.BoolValue(true), Name: types.StringValue("Cloudflare DNS"), Description: types.StringValue(""),
		Method: types.StringValue("dns01"), DNSService: types.StringValue("dns_cf"),
		DNSNsupdateServer: types.StringValue(""), DNSNsupdateZone: types.StringValue(""),
		DNSCfAccountID: types.StringValue(""), DNSCfZoneID: types.StringValue("zone-id"),
		DNSNsupdateKeyVersion: types.Int64Value(0), DNSCfTokenVersion: types.Int64Value(3),
	}
	sent := validationToAPI(plan, validationSecrets{CfToken: "runtime-token"})
	if sent.DNSService.String() != "dns_cf" || sent.DNSCfToken != "runtime-token" || sent.DNSCfZoneID != "zone-id" || sent.DNSNsupdateKey != "" {
		t.Fatalf("validationToAPI() = %+v", sent)
	}

	remote := &apiacme.Validation{Enabled: "1", Name: "Cloudflare DNS", Method: api.SelectedMap("dns01"), DNSService: api.SelectedMap("dns_cf"), DNSCfToken: "runtime-token", DNSCfZoneID: "zone-id"}
	got := validationFromAPI("validation-id", remote, plan)
	if !got.DNSCfToken.IsNull() || !got.DNSNsupdateKey.IsNull() {
		t.Fatal("a secret reached the state model")
	}
	if !got.DNSCfTokenConfigured.ValueBool() || got.DNSNsupdateKeyConfigured.ValueBool() {
		t.Fatalf("configured flags = cf %v, nsupdate %v", got.DNSCfTokenConfigured, got.DNSNsupdateKeyConfigured)
	}
	if got.DNSCfTokenVersion.ValueInt64() != 3 || got.DNSCfZoneID.ValueString() != "zone-id" {
		t.Fatalf("version or zone not carried: %+v", got)
	}
}

func TestUpdateKeepsRemoteSecretsUnlessSupplied(t *testing.T) {
	remote := &apiacme.Validation{DNSNsupdateKey: "remote-key", DNSCfToken: "remote-token"}
	if got := updateSecrets(remote, validationSecrets{}); got.CfToken != "remote-token" || got.NsupdateKey != "remote-key" {
		t.Errorf("nothing supplied: %+v", got)
	}
	if got := updateSecrets(remote, validationSecrets{CfToken: "new-token"}); got.CfToken != "new-token" || got.NsupdateKey != "remote-key" {
		t.Errorf("new token: %+v", got)
	}
}

func validationConfig(t *testing.T, values map[string]tftypes.Value) tfsdk.Config {
	t.Helper()
	s := validationResourceSchema()
	typ := s.Type().TerraformType(context.Background()).(tftypes.Object)
	all := map[string]tftypes.Value{}
	for name, attrType := range typ.AttributeTypes {
		all[name] = tftypes.NewValue(attrType, nil)
	}
	for name, v := range values {
		all[name] = v
	}
	return tfsdk.Config{Schema: s, Raw: tftypes.NewValue(typ, all)}
}

func TestValidationConfigRequiresNsupdateSettingsOnlyForNsupdate(t *testing.T) {
	str := func(s string) tftypes.Value { return tftypes.NewValue(tftypes.String, s) }
	for _, tc := range []struct {
		name    string
		values  map[string]tftypes.Value
		wantErr bool
	}{
		{"cloudflare without nsupdate settings", map[string]tftypes.Value{"name": str("cf"), "dns_service": str("dns_cf")}, false},
		{"default service without server", map[string]tftypes.Value{"name": str("ns"), "dns_nsupdate_zone": str("example.com")}, true},
		{"nsupdate without zone", map[string]tftypes.Value{"name": str("ns"), "dns_service": str("dns_nsupdate"), "dns_nsupdate_server": str("10.0.0.53")}, true},
		{"nsupdate complete", map[string]tftypes.Value{"name": str("ns"), "dns_service": str("dns_nsupdate"), "dns_nsupdate_server": str("10.0.0.53"), "dns_nsupdate_zone": str("example.com")}, false},
	} {
		resp := &resource.ValidateConfigResponse{}
		(&validationResource{}).ValidateConfig(context.Background(), resource.ValidateConfigRequest{Config: validationConfig(t, tc.values)}, resp)
		if got := resp.Diagnostics.HasError(); got != tc.wantErr {
			t.Errorf("%s: error = %v (%v), want %v", tc.name, got, resp.Diagnostics, tc.wantErr)
		}
	}
}

func TestValidationUpgradeStateFromV0(t *testing.T) {
	ctx := context.Background()
	prior := validationResourceSchemaV0()
	current := validationResourceSchema()
	priorType := prior.Type().TerraformType(ctx)
	req := resource.UpgradeStateRequest{State: &tfsdk.State{Schema: prior, Raw: tftypes.NewValue(priorType, map[string]tftypes.Value{
		"id":                          tftypes.NewValue(tftypes.String, "validation-id"),
		"enabled":                     tftypes.NewValue(tftypes.Bool, true),
		"name":                        tftypes.NewValue(tftypes.String, "rfc2136"),
		"description":                 tftypes.NewValue(tftypes.String, ""),
		"method":                      tftypes.NewValue(tftypes.String, "dns01"),
		"dns_service":                 tftypes.NewValue(tftypes.String, "dns_nsupdate"),
		"dns_nsupdate_server":         tftypes.NewValue(tftypes.String, "10.0.0.53"),
		"dns_nsupdate_zone":           tftypes.NewValue(tftypes.String, "example.com"),
		"dns_nsupdate_key":            tftypes.NewValue(tftypes.String, nil),
		"dns_nsupdate_key_version":    tftypes.NewValue(tftypes.Number, 2),
		"dns_nsupdate_key_configured": tftypes.NewValue(tftypes.Bool, true),
	})}}
	resp := &resource.UpgradeStateResponse{State: tfsdk.State{Schema: current, Raw: tftypes.NewValue(current.Type().TerraformType(ctx), nil)}}
	(&validationResource{}).UpgradeState(ctx)[0].StateUpgrader(ctx, req, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("upgrade: %v", resp.Diagnostics)
	}
	var got validationResourceModel
	if diags := resp.State.Get(ctx, &got); diags.HasError() {
		t.Fatalf("read upgraded state: %v", diags)
	}
	if got.DNSNsupdateServer.ValueString() != "10.0.0.53" || got.DNSNsupdateKeyVersion.ValueInt64() != 2 || !got.DNSNsupdateKeyConfigured.ValueBool() {
		t.Errorf("nsupdate fields not carried: %+v", got)
	}
	if got.DNSCfTokenVersion.ValueInt64() != 0 || !got.DNSCfToken.IsNull() || got.DNSCfZoneID.ValueString() != "" {
		t.Errorf("cloudflare fields not initialised: %+v", got)
	}
}
