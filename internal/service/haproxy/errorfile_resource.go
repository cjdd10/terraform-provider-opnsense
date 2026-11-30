package haproxy

import (
	"context"

	apihaproxy "github.com/biptec/opnsense-go/pkg/haproxy"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ resource.Resource = &errorfileResource{}
var _ resource.ResourceWithConfigure = &errorfileResource{}
var _ resource.ResourceWithImportState = &errorfileResource{}

type errorfileResource struct{ resourceClient }

func newErrorfileResource() resource.Resource { return &errorfileResource{} }
func (r *errorfileResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_haproxy_errorfile"
}
func (r *errorfileResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = errorfileResourceSchema()
}
func (r *errorfileResource) ops() crudOperations[errorfileModel, apihaproxy.Errorfile] {
	return crudOperations[errorfileModel, apihaproxy.Errorfile]{Name: "HAProxy Error File", Convert: errorfileModelToAPI, Expand: errorfileAPIToModel, Add: r.client.Haproxy().AddErrorfile, Get: r.client.Haproxy().GetErrorfile, Update: r.client.Haproxy().UpdateErrorfile, Delete: r.client.Haproxy().DeleteErrorfile, GetID: func(d *errorfileModel) string { return d.ID.ValueString() }, SetID: func(d *errorfileModel, id string) { d.ID = types.StringValue(id) }, Apply: r.applyHAProxyConfig}
}
func (r *errorfileResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	createResource(ctx, req, resp, r.ops())
}
func (r *errorfileResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	readResource(ctx, req, resp, r.ops())
}
func (r *errorfileResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	updateResource(ctx, req, resp, r.ops())
}
func (r *errorfileResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	deleteResource(ctx, req, resp, r.ops())
}
func (r *errorfileResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
