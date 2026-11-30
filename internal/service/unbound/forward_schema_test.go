package unbound

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/biptec/opnsense-go/pkg/api"
	"github.com/biptec/opnsense-go/pkg/opnsense"
	apiunbound "github.com/biptec/opnsense-go/pkg/unbound"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestForwardTypeTranslation(t *testing.T) {
	for schemaValue, apiValue := range map[string]string{"query": "forward", "dot": "dot"} {
		if got := forwardTypeToAPI(schemaValue); got != apiValue {
			t.Errorf("forwardTypeToAPI(%q) = %q, want %q", schemaValue, got, apiValue)
		}
		if got := forwardTypeFromAPI(apiValue); got != schemaValue {
			t.Errorf("forwardTypeFromAPI(%q) = %q, want %q", apiValue, got, schemaValue)
		}
	}
}

func TestConvertForwardType(t *testing.T) {
	for _, tc := range []struct{ schemaValue, apiValue string }{{"query", "forward"}, {"dot", "dot"}} {
		model := &forwardResourceModel{
			Enabled: types.BoolValue(true), Domain: types.StringValue(""),
			Type: types.StringValue(tc.schemaValue), ServerIP: types.StringValue("1.1.1.1"),
			ServerPort: types.Int64Value(853), VerifyCN: types.StringValue("cloudflare-dns.com"),
		}
		apiStruct, err := convertForwardSchemaToStruct(model)
		if err != nil {
			t.Fatal(err)
		}
		if got := apiStruct.Type.String(); got != tc.apiValue {
			t.Errorf("type %q sent as %q, want %q", tc.schemaValue, got, tc.apiValue)
		}
		back, err := convertForwardStructToSchema(apiStruct)
		if err != nil {
			t.Fatal(err)
		}
		if got := back.Type.ValueString(); got != tc.schemaValue {
			t.Errorf("type %q read back as %q", tc.schemaValue, got)
		}
	}
}

// OPNsense returns the type as an option list; the selected key is what counts.
func TestForwardTypeFromOptionList(t *testing.T) {
	var forward apiunbound.Forward
	body := `{"enabled":"1","domain":"","server":"1.1.1.1","port":"853","verify":"cloudflare-dns.com",
		"type":{"forward":{"value":"Forward","selected":0},"dot":{"value":"DNS over TLS","selected":1}}}`
	if err := json.Unmarshal([]byte(body), &forward); err != nil {
		t.Fatal(err)
	}
	model, err := convertForwardStructToSchema(&forward)
	if err != nil {
		t.Fatal(err)
	}
	if got := model.Type.ValueString(); got != "dot" {
		t.Fatalf("type = %q, want dot", got)
	}
}

// Create and Update must call the endpoint pair matching the type: OPNsense
// sets the stored type from the endpoint, not from the request body.
func TestForwardWritesUseTypeSpecificEndpoints(t *testing.T) {
	var mu sync.Mutex
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		mu.Lock()
		paths = append(paths, r.Method+" "+r.URL.Path)
		mu.Unlock()
		switch r.URL.Path {
		case "/api/unbound/settings/addForward", "/api/unbound/settings/addDot":
			_ = json.NewEncoder(w).Encode(map[string]any{"result": "saved", "uuid": "test-uuid"})
		case "/api/unbound/settings/setForward/test-uuid", "/api/unbound/settings/setDot/test-uuid":
			_ = json.NewEncoder(w).Encode(map[string]any{"result": "saved"})
		case "/api/unbound/service/reconfigure":
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	r := &forwardResource{client: opnsense.NewClient(api.NewClient(api.Options{Uri: server.URL}))}
	ctx := context.Background()
	for _, tc := range []struct{ apiType, add, set string }{
		{"forward", "/api/unbound/settings/addForward", "/api/unbound/settings/setForward/test-uuid"},
		{"dot", "/api/unbound/settings/addDot", "/api/unbound/settings/setDot/test-uuid"},
	} {
		mu.Lock()
		paths = nil
		mu.Unlock()
		forward := &apiunbound.Forward{Enabled: "1", Type: api.SelectedMap(tc.apiType), Server: "1.1.1.1", Port: "53"}
		if id, err := r.addForward(ctx, forward); err != nil || id != "test-uuid" {
			t.Fatalf("%s: add = %q, %v", tc.apiType, id, err)
		}
		if err := r.updateForward(ctx, "test-uuid", forward); err != nil {
			t.Fatalf("%s: update: %v", tc.apiType, err)
		}
		mu.Lock()
		got := append([]string(nil), paths...)
		mu.Unlock()
		want := map[string]bool{"POST " + tc.add: false, "POST " + tc.set: false}
		for _, p := range got {
			if _, ok := want[p]; ok {
				want[p] = true
			}
		}
		for p, seen := range want {
			if !seen {
				t.Errorf("%s: no %s; requests were %v", tc.apiType, p, got)
			}
		}
	}
}

func TestForwardUpgradeStateFromV0(t *testing.T) {
	ctx := context.Background()
	prior := forwardResourceSchemaV0()
	current := forwardResourceSchema()
	if current.Version != 1 {
		t.Fatalf("schema version = %d, want 1", current.Version)
	}

	priorType := prior.Type().TerraformType(ctx)
	req := resource.UpgradeStateRequest{State: &tfsdk.State{Schema: prior, Raw: tftypes.NewValue(priorType, map[string]tftypes.Value{
		"enabled":     tftypes.NewValue(tftypes.Bool, true),
		"domain":      tftypes.NewValue(tftypes.String, ""),
		"server_ip":   tftypes.NewValue(tftypes.String, "1.1.1.1"),
		"server_port": tftypes.NewValue(tftypes.Number, 853),
		"verify_cn":   tftypes.NewValue(tftypes.String, "cloudflare-dns.com"),
		"id":          tftypes.NewValue(tftypes.String, "test-uuid"),
	})}}
	resp := &resource.UpgradeStateResponse{State: tfsdk.State{Schema: current, Raw: tftypes.NewValue(current.Type().TerraformType(ctx), nil)}}

	upgrader := (&forwardResource{}).UpgradeState(ctx)[0]
	upgrader.StateUpgrader(ctx, req, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("upgrade: %v", resp.Diagnostics)
	}
	var got forwardResourceModel
	if diags := resp.State.Get(ctx, &got); diags.HasError() {
		t.Fatalf("read upgraded state: %v", diags)
	}
	if !got.Type.IsNull() {
		t.Errorf("type = %v, want null (Read fills it in)", got.Type)
	}
	if got.Id.ValueString() != "test-uuid" || got.ServerIP.ValueString() != "1.1.1.1" ||
		got.ServerPort.ValueInt64() != 853 || got.VerifyCN.ValueString() != "cloudflare-dns.com" || !got.Enabled.ValueBool() {
		t.Errorf("fields not carried over: %+v", got)
	}
}
