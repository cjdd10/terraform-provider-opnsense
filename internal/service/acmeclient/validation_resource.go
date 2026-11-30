package acmeclient

import (
	"context"

	apiacme "github.com/biptec/opnsense-go/pkg/acmeclient"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ resource.Resource = &validationResource{}
var _ resource.ResourceWithConfigure = &validationResource{}
var _ resource.ResourceWithImportState = &validationResource{}
var _ resource.ResourceWithValidateConfig = &validationResource{}
var _ resource.ResourceWithUpgradeState = &validationResource{}

type validationResource struct{ resourceClient }

func newValidationResource() resource.Resource { return &validationResource{} }
func (r *validationResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_acme_validation"
}
func (r *validationResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = validationResourceSchema()
}

// ValidateConfig: an RFC2136 validation needs its server and zone. A null
// dns_service means the default, dns_nsupdate; unknown values are checked
// again at apply.
func (r *validationResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var service, server, zone types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("dns_service"), &service)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("dns_nsupdate_server"), &server)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("dns_nsupdate_zone"), &zone)...)
	if resp.Diagnostics.HasError() || service.IsUnknown() {
		return
	}
	if !service.IsNull() && service.ValueString() != "dns_nsupdate" {
		return
	}
	for name, v := range map[string]types.String{"dns_nsupdate_server": server, "dns_nsupdate_zone": zone} {
		if !v.IsUnknown() && v.ValueString() == "" {
			resp.Diagnostics.AddAttributeError(path.Root(name), "Missing RFC2136 Setting", name+" is required when dns_service is dns_nsupdate.")
		}
	}
}

func (r *validationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan validationResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	var key, token types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("dns_nsupdate_key"), &key)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("dns_cf_token"), &token)...)
	if resp.Diagnostics.HasError() {
		return
	}
	secrets := validationSecrets{NsupdateKey: suppliedValue(key), CfToken: suppliedValue(token)}
	switch plan.DNSService.ValueString() {
	case "dns_cf":
		if secrets.CfToken == "" {
			resp.Diagnostics.AddError("Missing Cloudflare Token", "dns_cf_token is required when creating an ACME dns_cf validation.")
			return
		}
	default:
		if secrets.NsupdateKey == "" {
			resp.Diagnostics.AddError("Missing RFC2136 Key", "dns_nsupdate_key is required when creating an ACME nsupdate validation.")
			return
		}
	}
	id, err := r.client.Acmeclient().AddValidation(ctx, validationToAPI(&plan, secrets))
	if err != nil {
		resp.Diagnostics.AddError("Unable to Create ACME Validation", err.Error())
		return
	}
	remote, err := r.client.Acmeclient().GetValidation(ctx, id)
	if err != nil {
		plan.ID = types.StringValue(id)
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		resp.Diagnostics.AddError("ACME Validation Created but Read Failed", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, validationFromAPI(id, remote, &plan))...)
}
func (r *validationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var old validationResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &old)...)
	if resp.Diagnostics.HasError() {
		return
	}
	remote, err := r.client.Acmeclient().GetValidation(ctx, old.ID.ValueString())
	if err != nil {
		if isNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Unable to Read ACME Validation", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, validationFromAPI(old.ID.ValueString(), remote, &old))...)
}
func (r *validationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, old validationResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &old)...)
	var key, token types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("dns_nsupdate_key"), &key)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("dns_cf_token"), &token)...)
	if resp.Diagnostics.HasError() {
		return
	}
	supplied := validationSecrets{NsupdateKey: suppliedValue(key), CfToken: suppliedValue(token)}
	if plan.DNSNsupdateKeyVersion.ValueInt64() != old.DNSNsupdateKeyVersion.ValueInt64() && supplied.NsupdateKey == "" {
		resp.Diagnostics.AddError("Missing Rotated RFC2136 Key", "dns_nsupdate_key_version changed but no write-only dns_nsupdate_key was supplied.")
		return
	}
	if plan.DNSCfTokenVersion.ValueInt64() != old.DNSCfTokenVersion.ValueInt64() && supplied.CfToken == "" {
		resp.Diagnostics.AddError("Missing Rotated Cloudflare Token", "dns_cf_token_version changed but no write-only dns_cf_token was supplied.")
		return
	}
	remote, err := r.client.Acmeclient().GetValidation(ctx, old.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Unable to Read ACME Validation", err.Error())
		return
	}
	secrets := updateSecrets(remote, supplied)
	if err := r.client.Acmeclient().UpdateValidation(ctx, old.ID.ValueString(), validationToAPI(&plan, secrets)); err != nil {
		resp.Diagnostics.AddError("Unable to Update ACME Validation", err.Error())
		return
	}
	updated, err := r.client.Acmeclient().GetValidation(ctx, old.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("ACME Validation Updated but Read Failed", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, validationFromAPI(old.ID.ValueString(), updated, &plan))...)
}
func (r *validationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state validationResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.Acmeclient().DeleteValidation(ctx, state.ID.ValueString()); err != nil && !isNotFound(err) {
		resp.Diagnostics.AddError("Unable to Delete ACME Validation", err.Error())
	}
}
func (r *validationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("dns_nsupdate_key_version"), int64(0))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("dns_cf_token_version"), int64(0))...)
}

// UpgradeState migrates schema version 0 (nsupdate only). The Cloudflare
// attributes start empty, with token version 0; the Read that follows the
// upgrade fills in the account and zone IDs and whether a token is set.
func (r *validationResource) UpgradeState(context.Context) map[int64]resource.StateUpgrader {
	prior := validationResourceSchemaV0()
	return map[int64]resource.StateUpgrader{
		0: {
			PriorSchema: &prior,
			StateUpgrader: func(ctx context.Context, req resource.UpgradeStateRequest, resp *resource.UpgradeStateResponse) {
				var old validationResourceModelV0
				resp.Diagnostics.Append(req.State.Get(ctx, &old)...)
				if resp.Diagnostics.HasError() {
					return
				}
				resp.Diagnostics.Append(resp.State.Set(ctx, &validationResourceModel{
					ID: old.ID, Enabled: old.Enabled, Name: old.Name, Description: old.Description, Method: old.Method, DNSService: old.DNSService,
					DNSNsupdateServer: old.DNSNsupdateServer, DNSNsupdateZone: old.DNSNsupdateZone, DNSNsupdateKey: types.StringNull(),
					DNSNsupdateKeyVersion: old.DNSNsupdateKeyVersion, DNSNsupdateKeyConfigured: old.DNSNsupdateKeyConfigured,
					DNSCfToken: types.StringNull(), DNSCfTokenVersion: types.Int64Value(0), DNSCfTokenConfigured: types.BoolValue(false),
					DNSCfAccountID: types.StringValue(""), DNSCfZoneID: types.StringValue(""),
				})...)
			},
		},
	}
}

// updateSecrets picks the secrets to send on update. Every field is sent, so
// OPNsense's current secrets are kept unless config supplies new ones: a
// plan that doesn't mention a token must not blank it.
func updateSecrets(remote *apiacme.Validation, supplied validationSecrets) validationSecrets {
	secrets := validationSecrets{NsupdateKey: remote.DNSNsupdateKey, CfToken: remote.DNSCfToken}
	if supplied.NsupdateKey != "" {
		secrets.NsupdateKey = supplied.NsupdateKey
	}
	if supplied.CfToken != "" {
		secrets.CfToken = supplied.CfToken
	}
	return secrets
}

// suppliedValue is a write-only config value, or "" when it's null or
// unknown.
func suppliedValue(v types.String) string {
	if v.IsNull() || v.IsUnknown() {
		return ""
	}
	return v.ValueString()
}
