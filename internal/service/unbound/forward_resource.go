package unbound

import (
	"context"
	"errors"
	"fmt"

	"github.com/biptec/opnsense-go/pkg/api"
	"github.com/biptec/opnsense-go/pkg/errs"
	"github.com/biptec/opnsense-go/pkg/opnsense"
	"github.com/biptec/opnsense-go/pkg/unbound"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// OPNsense sets an entry's type from the endpoint, ignoring the "type" in the
// request body: add/setForward store type=forward, add/setDot store type=dot.
// So Create and Update go to the pair matching the wanted type. Get and
// delete don't filter on type, so Read and Delete always use the Forward
// variant, whichever one created the entry.
func forwardToDot(f *unbound.Forward) *unbound.Dot {
	return &unbound.Dot{
		Enabled:  f.Enabled,
		Domain:   f.Domain,
		Type:     f.Type,
		Server:   f.Server,
		Port:     f.Port,
		VerifyCN: f.VerifyCN,
	}
}

func (r *forwardResource) addForward(ctx context.Context, forward *unbound.Forward) (string, error) {
	if forward.Type.String() == "dot" {
		return r.client.Unbound().AddDot(ctx, forwardToDot(forward))
	}
	return r.client.Unbound().AddForward(ctx, forward)
}

func (r *forwardResource) updateForward(ctx context.Context, id string, forward *unbound.Forward) error {
	if forward.Type.String() == "dot" {
		return r.client.Unbound().UpdateDot(ctx, id, forwardToDot(forward))
	}
	return r.client.Unbound().UpdateForward(ctx, id, forward)
}

// Ensure provider defined types fully satisfy framework interfaces.
var _ resource.Resource = &forwardResource{}
var _ resource.ResourceWithConfigure = &forwardResource{}
var _ resource.ResourceWithImportState = &forwardResource{}
var _ resource.ResourceWithUpgradeState = &forwardResource{}

func newForwardResource() resource.Resource {
	return &forwardResource{}
}

// forwardResource defines the resource implementation.
type forwardResource struct {
	client opnsense.Client
}

func (r *forwardResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_unbound_forward"
}

func (r *forwardResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = forwardResourceSchema()
}

func (r *forwardResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	// Prevent panic if the provider has not been configured.
	if req.ProviderData == nil {
		return
	}

	apiClient, ok := req.ProviderData.(*api.Client)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf("Expected *opnsense.Client, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)
		return
	}

	r.client = opnsense.NewClient(apiClient)
}

func (r *forwardResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data *forwardResourceModel

	// Read Terraform plan data into the model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	// Convert TF schema OPNsense struct
	forward, err := convertForwardSchemaToStruct(data)
	if err != nil {
		resp.Diagnostics.AddError("Client Error",
			fmt.Sprintf("Unable to parse forward, got error: %s", err))
		return
	}

	// Add forward to unbound
	id, err := r.addForward(ctx, forward)
	if err != nil {
		if id != "" {
			data.Id = types.StringValue(id)

			// Read back so state captures API-normalised values (defaults,
			// sorting, trimming); fall back to plan-only state if the
			// read-back fails so the upstream resource isn't orphaned.
			if readStruct, readErr := r.client.Unbound().GetForward(ctx, id); readErr == nil {
				if readModel, convErr := convertForwardStructToSchema(readStruct); convErr == nil {
					readModel.Id = data.Id
					data = readModel
				}
			}

			resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
		}

		resp.Diagnostics.AddError("Client Error",
			fmt.Sprintf("Unable to create forward, got error: %s", err))
		return
	}

	// Tag new resource with ID from OPNsense
	data.Id = types.StringValue(id)

	// Write logs using the tflog package
	tflog.Trace(ctx, "created a resource")

	// Save data into Terraform state
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *forwardResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data *forwardResourceModel

	// Read Terraform prior state data into the model
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	// Get forward from OPNsense unbound API
	forward, err := r.client.Unbound().GetForward(ctx, data.Id.ValueString())
	if err != nil {
		var notFoundError *errs.NotFoundError
		if errors.As(err, &notFoundError) {
			tflog.Warn(ctx, "forward not present in remote, removing from state")
			resp.State.RemoveResource(ctx)
			return
		}

		resp.Diagnostics.AddError("Client Error",
			fmt.Sprintf("Unable to read forward, got error: %s", err))
		return
	}

	// Convert OPNsense struct to TF schema
	forwardModel, err := convertForwardStructToSchema(forward)
	if err != nil {
		resp.Diagnostics.AddError("Client Error",
			fmt.Sprintf("Unable to read forward, got error: %s", err))
		return
	}

	// ID cannot be added by convert... func, have to add here
	forwardModel.Id = data.Id

	// Save updated data into Terraform state
	resp.Diagnostics.Append(resp.State.Set(ctx, &forwardModel)...)
}

func (r *forwardResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data *forwardResourceModel

	// Read Terraform plan data into the model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	// Convert TF schema OPNsense struct
	forward, err := convertForwardSchemaToStruct(data)
	if err != nil {
		resp.Diagnostics.AddError("Client Error",
			fmt.Sprintf("Unable to parse forward, got error: %s", err))
		return
	}

	// Update forward in unbound
	err = r.updateForward(ctx, data.Id.ValueString(), forward)
	if err != nil {
		resp.Diagnostics.AddError("Client Error",
			fmt.Sprintf("Unable to create forward, got error: %s", err))
		return
	}

	// Save updated data into Terraform state
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *forwardResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data *forwardResourceModel

	// Read Terraform prior state data into the model
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.Unbound().DeleteForward(ctx, data.Id.ValueString())

	if err != nil {
		resp.Diagnostics.AddError("Client Error",
			fmt.Sprintf("Unable to delete forward, got error: %s", err))
		return
	}
}

func (r *forwardResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// UpgradeState migrates state from schema version 0, which had no `type`.
// It's left null here; the Read that follows the upgrade fills it in from
// OPNsense. State written by browningluke/opnsense (which had `type`) also
// arrives as version 0: the framework drops the attribute V0 doesn't know.
func (r *forwardResource) UpgradeState(context.Context) map[int64]resource.StateUpgrader {
	prior := forwardResourceSchemaV0()
	return map[int64]resource.StateUpgrader{
		0: {
			PriorSchema: &prior,
			StateUpgrader: func(ctx context.Context, req resource.UpgradeStateRequest, resp *resource.UpgradeStateResponse) {
				var old forwardResourceModelV0
				resp.Diagnostics.Append(req.State.Get(ctx, &old)...)
				if resp.Diagnostics.HasError() {
					return
				}
				resp.Diagnostics.Append(resp.State.Set(ctx, &forwardResourceModel{
					Enabled:    old.Enabled,
					Domain:     old.Domain,
					Type:       types.StringNull(),
					ServerIP:   old.ServerIP,
					ServerPort: old.ServerPort,
					VerifyCN:   old.VerifyCN,
					Id:         old.Id,
				})...)
			},
		},
	}
}
