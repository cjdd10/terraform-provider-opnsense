package haproxy

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ datasource.DataSource = &errorfileDataSource{}
var _ datasource.DataSourceWithConfigure = &errorfileDataSource{}

type errorfileDataSource struct{ dataSourceClient }

func newErrorfileDataSource() datasource.DataSource { return &errorfileDataSource{} }
func (d *errorfileDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_haproxy_errorfile"
}
func (d *errorfileDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = errorfileDataSourceSchema()
}
func (d *errorfileDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	readDataSource(ctx, req, resp, "HAProxy Error File", d.client.Haproxy().GetErrorfile, errorfileAPIToModel, func(m *errorfileModel) string { return m.ID.ValueString() }, func(m *errorfileModel, id string) { m.ID = types.StringValue(id) })
}
