package provider

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/tensorworks-net/terraform-provider-tensorworks/internal/client"
)

// tensorworks_calendar_event: an event, often a repeating one (a standup, a review), kept as configured. Changes
// made to single occurrences in the app are left alone; changes to the series are put back.

type calendarEventResource struct{ base }

func newCalendarEventResource() resource.Resource { return &calendarEventResource{} }

type calendarEventModel struct {
	ID          types.String `tfsdk:"id"`
	ProjectID   types.String `tfsdk:"project_id"`
	CalendarID  types.String `tfsdk:"calendar_id"`
	Title       types.String `tfsdk:"title"`
	Description types.String `tfsdk:"description"`
	Location    types.String `tfsdk:"location"`
	Link        types.String `tfsdk:"link"`
	AllDay      types.Bool   `tfsdk:"all_day"`
	Start       types.String `tfsdk:"start"`
	End         types.String `tfsdk:"end"`
	Timezone    types.String `tfsdk:"timezone"`
	Color       types.String `tfsdk:"color"`
	Recurrence  types.String `tfsdk:"recurrence"`
	Free        types.Bool   `tfsdk:"free"`
	Reminders   types.List   `tfsdk:"reminders"`
	Guests      types.Set    `tfsdk:"guests"`
}

type eventJSON struct {
	ID          string  `json:"id"`
	Title       string  `json:"title"`
	Description *string `json:"description"`
	Location    string  `json:"location"`
	Link        string  `json:"link"`
	AllDay      bool    `json:"all_day"`
	Start       string  `json:"start"`
	Duration    int64   `json:"duration"`
	Timezone    *string `json:"timezone"`
	Color       *string `json:"color"`
	Recurrence  *string `json:"recurrence"`
	Free        bool    `json:"free"`
	Reminders   string  `json:"reminders"` // minutes, comma separated
	Guests      []struct {
		ID string `json:"id"`
	} `json:"guests"`
}

func (r *calendarEventResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_calendar_event"
}

func (r *calendarEventResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	text := func(d string) schema.StringAttribute {
		return schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(""), MarkdownDescription: d}
	}
	when := stringValidator{`^\d{4}-\d{2}-\d{2}(T\d{2}:\d{2})?$`, "YYYY-MM-DD or YYYY-MM-DDTHH:MM"}
	resp.Schema = schema.Schema{
		MarkdownDescription: "An event of a `tensorworks_calendar`, such as a weekly standup (`recurrence`). Changes made in the app to single occurrences are left alone; changes to the whole series are put back. Destroying it deletes every occurrence.",
		Attributes: map[string]schema.Attribute{
			"id":          idAttribute("The event id."),
			"project_id":  projectIDAttribute(),
			"calendar_id": parentAttribute("The calendar."),
			"title":       schema.StringAttribute{Required: true, MarkdownDescription: "Its title."},
			"description": text("What it is about."),
			"location":    text("Where it happens."),
			"link":        text("A web address to join it (a video call) or read about it."),
			"all_day":     schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(false), MarkdownDescription: "An all-day event, on days (`YYYY-MM-DD`). Default false: a timed event, at wall times (`YYYY-MM-DDTHH:MM`)."},
			"start":       schema.StringAttribute{Required: true, Validators: []validator.String{when}, MarkdownDescription: "When it (the first occurrence) starts: `YYYY-MM-DDTHH:MM` in `timezone`, or a day for an all-day event."},
			"end": schema.StringAttribute{
				Optional: true, Computed: true, Validators: []validator.String{when},
				MarkdownDescription: "When the first occurrence ends (an all-day event’s last day). Left out, a new event lasts an hour (a day), and a changed start keeps how long it lasts.",
			},
			"timezone": schema.StringAttribute{
				Optional: true, Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
				MarkdownDescription: "The IANA time zone its wall times are in, such as `America/New_York`. Default the calendar’s.",
			},
			"color":      schema.StringAttribute{Optional: true, MarkdownDescription: "One of the calendar colors; left out, the calendar’s."},
			"recurrence": schema.StringAttribute{Optional: true, MarkdownDescription: "How it repeats, as an RRULE: `FREQ=WEEKLY;BYDAY=MO,TU,WE,TH,FR` (weekdays), `FREQ=MONTHLY;BYDAY=-1FR` (the last Friday), with `INTERVAL`, `COUNT` or `UNTIL=YYYYMMDD`. Left out, it happens once."},
			"free":       schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(false), MarkdownDescription: "Shown as free time rather than busy. Default false."},
			"reminders": schema.ListAttribute{
				ElementType: types.Int64Type, Optional: true, Computed: true, PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()},
				MarkdownDescription: "Reminders, in minutes before it starts. Left out, it keeps the ones it has.",
			},
			"guests": schema.SetAttribute{ElementType: types.StringType, Optional: true, MarkdownDescription: "The people invited (ids from `tensorworks_people`), to every occurrence. Left out, guests added in the app stay."},
		},
	}
}

func (r *calendarEventResource) args(ctx context.Context, m *calendarEventModel, diags *diag.Diagnostics) map[string]any {
	args := map[string]any{
		"title": m.Title.ValueString(), "description": m.Description.ValueString(), "location": m.Location.ValueString(), "link": m.Link.ValueString(),
		"all_day": m.AllDay.ValueBool(), "start": m.Start.ValueString(), "free": m.Free.ValueBool(),
		"color": nil, "recurrence": nil,
	}
	setString(args, "end", m.End)
	setString(args, "timezone", m.Timezone)
	setString(args, "color", m.Color)
	setString(args, "recurrence", m.Recurrence)
	if known(m.Reminders) {
		var mins []int64
		diags.Append(m.Reminders.ElementsAs(ctx, &mins, false)...)
		if mins == nil {
			mins = []int64{}
		}
		args["reminders"] = mins
	}
	if known(m.Guests) {
		args["guests"] = orEmpty(stringSet(ctx, m.Guests, diags))
	}
	return args
}

func (r *calendarEventResource) fill(m *calendarEventModel, e *eventJSON) {
	m.ID, m.Title, m.Location, m.Link = types.StringValue(e.ID), types.StringValue(e.Title), types.StringValue(e.Location), types.StringValue(e.Link)
	m.Description = types.StringValue("")
	if e.Description != nil {
		m.Description = types.StringValue(*e.Description)
	}
	m.AllDay, m.Free, m.Start = types.BoolValue(e.AllDay), types.BoolValue(e.Free), types.StringValue(e.Start)
	m.Timezone = stringOrNull(e.Timezone)
	m.Color, m.Recurrence = stringOrNull(e.Color), stringOrNull(e.Recurrence)
	m.End = types.StringValue(eventEnd(e))
	mins := []attr.Value{}
	for _, part := range strings.Split(e.Reminders, ",") {
		if n, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64); err == nil {
			mins = append(mins, types.Int64Value(n))
		}
	}
	m.Reminders = types.ListValueMust(types.Int64Type, mins)
	guests := make([]string, len(e.Guests))
	for i, g := range e.Guests {
		guests[i] = g.ID
	}
	sort.Strings(guests)
	m.Guests = setOrNull(guests, m.Guests)
}

// eventEnd is where the first occurrence ends, as the API reckons it (the end it answers for an event): an
// all-day event's last day, or the wall time duration minutes on in its zone.
func eventEnd(e *eventJSON) string {
	if e.AllDay {
		day, err := time.Parse("2006-01-02", e.Start[:min(10, len(e.Start))])
		if err != nil {
			return e.Start
		}
		return day.AddDate(0, 0, int(max(1, e.Duration)-1)).Format("2006-01-02")
	}
	zone := "UTC"
	if e.Timezone != nil {
		zone = *e.Timezone
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		loc = time.UTC
	}
	start, err := time.ParseInLocation("2006-01-02T15:04", e.Start, loc)
	if err != nil {
		return e.Start
	}
	return start.Add(time.Duration(e.Duration) * time.Minute).In(loc).Format("2006-01-02T15:04")
}

func (r *calendarEventResource) get(ctx context.Context, m *calendarEventModel) (*eventJSON, error) {
	var e eventJSON
	err := r.client.Call(ctx, "calendar_get_event", client.Scope(m.ProjectID.ValueString(), m.CalendarID.ValueString(), map[string]any{"event_id": m.ID.ValueString()}), &e)
	if client.IsNotFound(err) {
		return nil, nil
	}
	return &e, err
}

func (r *calendarEventResource) save(ctx context.Context, m *calendarEventModel, diags *diag.Diagnostics) {
	args := r.args(ctx, m, diags)
	if diags.HasError() {
		return
	}
	if known(m.ID) {
		args["event_id"], args["apply_to"] = m.ID.ValueString(), "all"
	}
	var e eventJSON
	if err := r.client.Call(ctx, "calendar_save_event", client.Scope(m.ProjectID.ValueString(), m.CalendarID.ValueString(), args), &e); err != nil {
		apiError(diags, "saving the event", err)
		return
	}
	r.fill(m, &e)
}

func (r *calendarEventResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan calendarEventModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = types.StringNull()
	if plan.Timezone.IsUnknown() {
		plan.Timezone = types.StringNull()
	}
	if plan.End.IsUnknown() {
		plan.End = types.StringNull()
	}
	r.save(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *calendarEventResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state calendarEventModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	e, err := r.get(ctx, &state)
	if err != nil {
		apiError(&resp.Diagnostics, "reading the event", err)
		return
	}
	if e == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	r.fill(&state, e)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *calendarEventResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state calendarEventModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = state.ID
	if plan.Timezone.IsUnknown() {
		plan.Timezone = state.Timezone
	}
	if plan.End.IsUnknown() { // left out: a changed start keeps how long it lasts
		plan.End = types.StringNull()
	}
	r.save(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *calendarEventResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state calendarEventModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.Call(ctx, "calendar_delete_event", client.Scope(state.ProjectID.ValueString(), state.CalendarID.ValueString(), map[string]any{"event_id": state.ID.ValueString(), "apply_to": "all"}), nil)
	if err != nil && !isGone(err) {
		apiError(&resp.Diagnostics, "deleting the event", err)
	}
}

func (r *calendarEventResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importParts(ctx, req, resp, "project_id", "calendar_id", "id")
}
