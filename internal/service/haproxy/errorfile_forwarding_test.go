package haproxy

import (
	"context"
	"testing"

	"github.com/biptec/opnsense-go/pkg/api"
	apihaproxy "github.com/biptec/opnsense-go/pkg/haproxy"
	"github.com/biptec/terraform-provider-opnsense/internal/tools"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestErrorfileCodeTranslation(t *testing.T) {
	model := &errorfileModel{Name: types.StringValue("Custom 403"), Description: types.StringNull(), Code: types.StringValue("403"), Content: types.StringValue("HTTP/1.1 403 Forbidden\r\n\r\n")}
	sent, err := errorfileModelToAPI(model)
	if err != nil {
		t.Fatal(err)
	}
	if sent.Code.String() != "x403" || sent.Content != model.Content.ValueString() {
		t.Fatalf("errorfileModelToAPI() = %+v", sent)
	}
	back, err := errorfileAPIToModel(sent)
	if err != nil {
		t.Fatal(err)
	}
	if back.Code.ValueString() != "403" || !back.Description.IsNull() {
		t.Fatalf("errorfileAPIToModel() = %+v", back)
	}

	codes := errorfileResourceSchema().Attributes["code"].(interface {
		StringValidators() []validator.String
	}).StringValidators()
	for value, want := range map[string]bool{"403": true, "504": true, "x403": false, "404": false} {
		resp := &validator.StringResponse{}
		for _, v := range codes {
			v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, resp)
		}
		if got := !resp.Diagnostics.HasError(); got != want {
			t.Errorf("code %q accepted = %v, want %v", value, got, want)
		}
	}
}

func TestFrontendLinkedErrorfilesRoundTrip(t *testing.T) {
	sent, err := frontendModelToAPI(&frontendModel{
		Name: types.StringValue("https_frontend"), Bind: tools.StringSliceToSet([]string{"0.0.0.0:443"}), Mode: types.StringValue("http"),
		SSLCertificates: tools.EmptySetValue(types.StringType), LinkedActions: tools.EmptySetValue(types.StringType),
		LinkedErrorfiles: tools.StringSliceToSet([]string{"errorfile-uuid"}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := []string(sent.LinkedErrorfiles); len(got) != 1 || got[0] != "errorfile-uuid" {
		t.Fatalf("LinkedErrorfiles sent = %v", got)
	}
	back, err := frontendAPIToModel(&apihaproxy.Frontend{Name: "https_frontend", Mode: api.SelectedMap("http"), LinkedErrorfiles: api.SelectedMapList{"errorfile-uuid"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := tools.SetToStringSlice(back.LinkedErrorfiles); len(got) != 1 || got[0] != "errorfile-uuid" {
		t.Fatalf("LinkedErrorfiles read = %v", got)
	}
}

func TestBackendForwardingRoundTrip(t *testing.T) {
	sent, err := backendModelToAPI(&backendModel{
		Name: types.StringValue("app_backend"), Mode: types.StringValue("http"), Algorithm: types.StringValue("source"),
		LinkedServers: tools.EmptySetValue(types.StringType),
		ForwardFor:    types.BoolValue(true), ForwardedHeader: types.BoolValue(true),
		ForwardedHeaderParams: tools.EmptySetValue(types.StringType), LinkedErrorfiles: tools.EmptySetValue(types.StringType),
	})
	if err != nil {
		t.Fatal(err)
	}
	if sent.ForwardFor != "1" || sent.ForwardedHeader != "1" || len(sent.ForwardedHeaderParameters) != 0 || len(sent.LinkedErrorfiles) != 0 {
		t.Fatalf("backendModelToAPI() = %+v", sent)
	}
	back, err := backendAPIToModel(&apihaproxy.Backend{Name: "app_backend", Mode: api.SelectedMap("http"), Algorithm: api.SelectedMap("source"), ForwardFor: "1", ForwardedHeader: "0", ForwardedHeaderParameters: api.SelectedMapList{"proto"}})
	if err != nil {
		t.Fatal(err)
	}
	if !back.ForwardFor.ValueBool() || back.ForwardedHeader.ValueBool() || len(tools.SetToStringSlice(back.ForwardedHeaderParams)) != 1 {
		t.Fatalf("backendAPIToModel() = %+v", back)
	}
}

func TestACLPathBegRoundTrip(t *testing.T) {
	sent, err := aclModelToAPI(&aclModel{Name: types.StringValue("acme_challenge"), Expression: types.StringValue("path_beg"), PathBeg: types.StringValue("/.well-known/acme-challenge/")})
	if err != nil {
		t.Fatal(err)
	}
	if sent.PathBeg != "/.well-known/acme-challenge/" || sent.Expression.String() != "path_beg" {
		t.Fatalf("aclModelToAPI() = %+v", sent)
	}
	back, err := aclAPIToModel(&apihaproxy.ACL{Name: "acme_challenge", Expression: api.SelectedMap("path_beg"), PathBeg: "/.well-known/acme-challenge/"})
	if err != nil {
		t.Fatal(err)
	}
	if back.PathBeg.ValueString() != "/.well-known/acme-challenge/" || !back.PathEnd.IsNull() {
		t.Fatalf("aclAPIToModel() = %+v", back)
	}
}
