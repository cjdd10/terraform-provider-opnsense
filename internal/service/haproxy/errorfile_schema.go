package haproxy

import (
	"strings"

	"github.com/biptec/opnsense-go/pkg/api"
	apihaproxy "github.com/biptec/opnsense-go/pkg/haproxy"
	"github.com/biptec/terraform-provider-opnsense/internal/tools"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type errorfileModel struct {
	Name        types.String `tfsdk:"name"`
	Description types.String `tfsdk:"description"`
	Code        types.String `tfsdk:"code"`
	Content     types.String `tfsdk:"content"`
	ID          types.String `tfsdk:"id"`
}

// errorfileCodes are the HTTP status codes os-haproxy accepts for an error
// file. OPNsense's option keys are the same numbers with an "x" in front
// (x403); the schema uses the plain number.
var errorfileCodes = []string{"200", "400", "403", "405", "408", "429", "500", "502", "503", "504"}

func errorfileResourceSchema() schema.Schema {
	return schema.Schema{Version: 1, MarkdownDescription: "Manages an OPNsense HAProxy error file: a custom HTTP response served instead of HAProxy's built-in page for one status code. Link it from `opnsense_haproxy_frontend` or `opnsense_haproxy_backend` with `linked_errorfiles`.", Attributes: map[string]schema.Attribute{
		"name":        schema.StringAttribute{Required: true, MarkdownDescription: "Unique error file name."},
		"description": schema.StringAttribute{Optional: true, MarkdownDescription: "Optional description."},
		"code":        schema.StringAttribute{Required: true, Validators: []validator.String{stringvalidator.OneOf(errorfileCodes...)}, MarkdownDescription: "HTTP status code this file replaces: `200`, `400`, `403`, `405`, `408`, `429`, `500`, `502`, `503` or `504`."},
		"content":     schema.StringAttribute{Required: true, MarkdownDescription: "The full HTTP response HAProxy sends, status line and headers included (for example `HTTP/1.1 403 Forbidden`, headers, a blank line, then the body)."},
		"id":          schema.StringAttribute{Computed: true, MarkdownDescription: "UUID of the HAProxy error file.", PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
	}}
}
func errorfileDataSourceSchema() dschema.Schema {
	return dschema.Schema{MarkdownDescription: "Reads an OPNsense HAProxy error file.", Attributes: map[string]dschema.Attribute{
		"id": dschema.StringAttribute{Required: true}, "name": dschema.StringAttribute{Computed: true}, "description": dschema.StringAttribute{Computed: true},
		"code": dschema.StringAttribute{Computed: true}, "content": dschema.StringAttribute{Computed: true},
	}}
}
func errorfileModelToAPI(d *errorfileModel) (*apihaproxy.Errorfile, error) {
	return &apihaproxy.Errorfile{Name: d.Name.ValueString(), Description: d.Description.ValueString(), Code: api.SelectedMap("x" + d.Code.ValueString()), Content: d.Content.ValueString()}, nil
}
func errorfileAPIToModel(d *apihaproxy.Errorfile) (*errorfileModel, error) {
	return &errorfileModel{Name: types.StringValue(d.Name), Description: tools.StringOrNull(d.Description), Code: types.StringValue(strings.TrimPrefix(d.Code.String(), "x")), Content: types.StringValue(d.Content)}, nil
}
