package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/tensorworks-net/terraform-provider-tensorworks/internal/client"
)

// tensorworks_calendar

type calendarModel struct {
	SpaceModel
	Color     types.String `tfsdk:"color"`
	Timezone  types.String `tfsdk:"timezone"`
	WeekStart types.Int64  `tfsdk:"week_start"`
}

func newCalendarResource() resource.Resource {
	return &spaceResource[calendarModel]{spec: spaceSpec[calendarModel]{
		kind: "calendar", typeName: "calendar",
		description: "A calendar in a project.",
		attrs: map[string]schema.Attribute{
			"color":      optionalString("Its color: "+joinCode(colors)+".", oneOf(colors...)),
			"timezone":   optionalString("Its IANA time zone, such as `America/New_York`. A new calendar takes the acting person’s, if their profile has one."),
			"week_start": optionalInt("The first day of its week, 0 (Sunday) to 6 (Saturday).", intBetween{0, 6}),
		},
		space: func(m *calendarModel) *SpaceModel { return &m.SpaceModel },
		apply: func(ctx context.Context, c *client.Client, plan, prior *calendarModel, _ versions) error {
			args := map[string]any{}
			var pc, pt *types.String
			var pw *types.Int64
			if prior != nil {
				pc, pt, pw = &prior.Color, &prior.Timezone, &prior.WeekStart
			}
			if changed(plan.Color, pc) {
				args["color"] = plan.Color.ValueString()
			}
			if changed(plan.Timezone, pt) {
				args["timezone"] = plan.Timezone.ValueString()
			}
			if changed(plan.WeekStart, pw) {
				args["week_start"] = plan.WeekStart.ValueInt64()
			}
			if len(args) == 0 {
				return nil
			}
			return c.Call(ctx, "calendar_update_settings", client.Scope(plan.ProjectID.ValueString(), plan.ID.ValueString(), args), nil)
		},
		read: func(ctx context.Context, c *client.Client, m *calendarModel, _ bool, _ versions) error {
			s, err := c.GetCalendarSettings(ctx, m.ProjectID.ValueString(), m.ID.ValueString())
			if err != nil {
				return err
			}
			m.Color = types.StringValue(s.Color)
			m.Timezone = stringOrNull(s.Timezone)
			m.WeekStart = types.Int64Value(s.WeekStart)
			return nil
		},
	}}
}

func joinCode(values []string) string {
	s := ""
	for i, v := range values {
		if i > 0 {
			s += ", "
		}
		s += "`" + v + "`"
	}
	return s
}

// tensorworks_website

type websiteModel struct {
	SpaceModel
	URL     types.String `tfsdk:"url"`
	Domains types.List   `tfsdk:"domains"`
}

func newWebsiteResource() resource.Resource {
	return &spaceResource[websiteModel]{spec: spaceSpec[websiteModel]{
		kind: "website", typeName: "website",
		description: "A website in a project, served at its own `tensorsites.net` address and any domains connected to it (see `tensorworks_website_address`). " +
			"A new website starts with a `default` layout, a `header` snippet, a `/` page and a `/404` page; a `tensorworks_website_template` of the same kind and name takes one of them over.",
		attrs: map[string]schema.Attribute{
			"url":     schema.StringAttribute{Computed: true, MarkdownDescription: "Its own address.", PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"domains": schema.ListAttribute{ElementType: types.StringType, Computed: true, MarkdownDescription: "The verified addresses it is served at.", PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()}},
		},
		space: func(m *websiteModel) *SpaceModel { return &m.SpaceModel },
		read: func(ctx context.Context, c *client.Client, m *websiteModel, _ bool, _ versions) error {
			w, err := c.GetWebsite(ctx, m.ProjectID.ValueString(), m.ID.ValueString())
			if err != nil {
				return err
			}
			m.URL = types.StringValue(w.URL)
			m.Domains = listOf(w.Domains)
			return nil
		},
	}}
}

// tensorworks_website_template

type websiteTemplateResource struct{ base }

func newWebsiteTemplateResource() resource.Resource { return &websiteTemplateResource{} }

type websiteTemplateModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	WebsiteID types.String `tfsdk:"website_id"`
	Kind      types.String `tfsdk:"kind"`
	Name      types.String `tfsdk:"name"`
	Body      types.String `tfsdk:"body"`
}

func (r *websiteTemplateResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_website_template"
}

func (r *websiteTemplateResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A template of a website: a page (named by its route), layout, snippet (Liquid) or data template (JSON). " +
			"Changes go live when the website is published (`tensorworks_website_release`). Creating one with the kind and name of a template the website already has (such as the `/` page every new website starts with) takes that one over.",
		Attributes: map[string]schema.Attribute{
			"id":         schema.StringAttribute{Computed: true, MarkdownDescription: "The template id. Renaming a template gives it a new id."},
			"project_id": projectIDAttribute(),
			"website_id": parentAttribute("The website."),
			"kind": schema.StringAttribute{
				Required: true, Validators: []validator.String{oneOf("page", "layout", "snippet", "data")},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}, MarkdownDescription: "`page`, `layout`, `snippet` or `data`.",
			},
			"name": schema.StringAttribute{Required: true, MarkdownDescription: "A page’s route (`/`, `/about`, `/blog/:slug`, `/feed.xml`); for other kinds, lowercase letters, digits, `-` and `_`, with `/` for folders."},
			"body": schema.StringAttribute{Required: true, MarkdownDescription: "Liquid, or JSON for a data template. Use `file()` to keep it beside the configuration."},
		},
	}
}

func (r *websiteTemplateResource) save(ctx context.Context, m *websiteTemplateModel, args map[string]any) error {
	var t client.Template
	if err := r.client.Call(ctx, "website_save_template", client.Scope(m.ProjectID.ValueString(), m.WebsiteID.ValueString(), args), &t); err != nil {
		return err
	}
	m.ID = types.StringValue(t.ID)
	m.Kind, m.Name, m.Body = types.StringValue(t.Kind), types.StringValue(t.Name), types.StringValue(t.Body)
	return nil
}

func (r *websiteTemplateResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan websiteTemplateModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	w, err := r.client.GetWebsite(ctx, plan.ProjectID.ValueString(), plan.WebsiteID.ValueString())
	if err != nil {
		apiError(&resp.Diagnostics, "reading the website", err)
		return
	}
	args := map[string]any{"kind": plan.Kind.ValueString(), "name": plan.Name.ValueString(), "body": plan.Body.ValueString()}
	for _, t := range w.Templates {
		if t.Kind == plan.Kind.ValueString() && t.Name == plan.Name.ValueString() {
			args = map[string]any{"template_id": t.ID, "body": plan.Body.ValueString()}
		}
	}
	if err := r.save(ctx, &plan, args); err != nil {
		apiError(&resp.Diagnostics, "saving the template", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *websiteTemplateResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state websiteTemplateModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var t client.Template
	err := r.client.Call(ctx, "website_get_template", client.Scope(state.ProjectID.ValueString(), state.WebsiteID.ValueString(), map[string]any{"template_id": state.ID.ValueString()}), &t)
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiError(&resp.Diagnostics, "reading the template", err)
		return
	}
	state.Kind, state.Name, state.Body = types.StringValue(t.Kind), types.StringValue(t.Name), types.StringValue(t.Body)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *websiteTemplateResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state websiteTemplateModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	args := map[string]any{"template_id": state.ID.ValueString()}
	if !plan.Name.Equal(state.Name) {
		args["name"] = plan.Name.ValueString()
	}
	if !plan.Body.Equal(state.Body) {
		args["body"] = plan.Body.ValueString()
	}
	if err := r.save(ctx, &plan, args); err != nil {
		apiError(&resp.Diagnostics, "saving the template", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *websiteTemplateResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state websiteTemplateModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.Call(ctx, "website_delete_template", client.Scope(state.ProjectID.ValueString(), state.WebsiteID.ValueString(), map[string]any{"template_id": state.ID.ValueString()}), nil)
	if err != nil && !isGone(err) {
		apiError(&resp.Diagnostics, "deleting the template", err)
	}
}

func (r *websiteTemplateResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importParts(ctx, req, resp, "project_id", "website_id", "id")
}

// tensorworks_website_release

type websiteReleaseResource struct{ base }

func newWebsiteReleaseResource() resource.Resource { return &websiteReleaseResource{} }

type websiteReleaseModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	WebsiteID types.String `tfsdk:"website_id"`
	Triggers  types.Map    `tfsdk:"triggers"`
	URL       types.String `tfsdk:"url"`
	Domains   types.List   `tfsdk:"domains"`
}

func (r *websiteReleaseResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_website_release"
}

func (r *websiteReleaseResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Publishes a website as it is when created, and again whenever `triggers` change (pass the templates’ ids and bodies so every change publishes). " +
			"Publishing fails, and nothing goes live, unless every template parses and every fixed route renders. Destroying it changes nothing: the website stays published.",
		Attributes: map[string]schema.Attribute{
			"id":         schema.StringAttribute{Computed: true, MarkdownDescription: "The release published (a SHA-256)."},
			"project_id": projectIDAttribute(),
			"website_id": parentAttribute("The website."),
			"triggers": schema.MapAttribute{
				ElementType: types.StringType, Optional: true, PlanModifiers: []planmodifier.Map{mapplanmodifier.RequiresReplace()},
				MarkdownDescription: "Any values; a change publishes again.",
			},
			"url":     schema.StringAttribute{Computed: true, MarkdownDescription: "The website’s own address."},
			"domains": schema.ListAttribute{ElementType: types.StringType, Computed: true, MarkdownDescription: "The verified addresses it is served at."},
		},
	}
}

func (r *websiteReleaseResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan websiteReleaseModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var rel client.Release
	if err := r.client.Call(ctx, "website_publish", client.Scope(plan.ProjectID.ValueString(), plan.WebsiteID.ValueString(), nil), &rel); err != nil {
		apiError(&resp.Diagnostics, "publishing the website", err)
		return
	}
	plan.ID, plan.URL, plan.Domains = types.StringValue(rel.Release), types.StringValue(rel.URL), listOf(rel.Domains)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// A release, once published, is history: nothing to read back but whether the website is still there.
func (r *websiteReleaseResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state websiteReleaseModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if _, err := r.client.GetWebsite(ctx, state.ProjectID.ValueString(), state.WebsiteID.ValueString()); client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
	} else if err != nil {
		apiError(&resp.Diagnostics, "reading the website", err)
	}
}

func (r *websiteReleaseResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan websiteReleaseModel
	resp.Diagnostics.Append(req.State.Get(ctx, &plan)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *websiteReleaseResource) Delete(context.Context, resource.DeleteRequest, *resource.DeleteResponse) {
}
