package client

import (
	"context"
	"fmt"
)

// The shapes tools answer, as far as the provider reads them. Fields it does not manage are left out.

// Version is what a read answers of a thing, which writes take as if_version: refused (conflict) if it changed since.
type Version = string

type Project struct {
	ID         string  `json:"id"`
	ParentID   *string `json:"parent_id"`
	Name       string  `json:"name"`
	ArchivedAt *string `json:"archived_at"`
	Version    Version `json:"version"`
}

// Space is a resource of a project (board, chat, files, calendar, website, domains, and the kinds behind feature flags: phones, crm, dashboards).
type Space struct {
	ID          string   `json:"id"`
	ProjectID   string   `json:"project_id"`
	Kind        string   `json:"kind"`
	Name        string   `json:"name"`
	ArchivedAt  *string  `json:"archived_at"`
	Permissions []string `json:"permissions"`
	Version     Version  `json:"version"`
}

type Person struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Email  string `json:"email"`
	Handle string `json:"handle"`
}

func (c *Client) ListProjects(ctx context.Context, archived bool) ([]Project, error) {
	var out []Project
	args := map[string]any{}
	if archived {
		args["archived"] = true
	}
	return out, c.Call(ctx, "list_projects", args, &out)
}

// GetProject answers the project with this id, archived or not, or nil when there is none.
func (c *Client) GetProject(ctx context.Context, id string) (*Project, error) {
	var p Project
	err := c.Call(ctx, "get_project", map[string]any{"project_id": id}, &p)
	if IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// FindProject answers the live project with this id, or nil when there is none (archived counts as gone).
func (c *Client) FindProject(ctx context.Context, id string) (*Project, error) {
	p, err := c.GetProject(ctx, id)
	if err != nil || p == nil || p.ArchivedAt != nil {
		return nil, err
	}
	return p, nil
}

func (c *Client) ListSpaces(ctx context.Context, projectID string) ([]Space, error) {
	var out []Space
	err := c.Call(ctx, "list_spaces", map[string]any{"project_id": projectID}, &out)
	if IsNotFound(err) {
		return nil, nil
	}
	return out, err
}

// GetSpace answers the resource with this id in a project, archived or not, or nil when there is none.
func (c *Client) GetSpace(ctx context.Context, projectID, id string) (*Space, error) {
	var s Space
	err := c.Call(ctx, "get_space", map[string]any{"project_id": projectID, "space_id": id}, &s)
	if IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

// FindSpace answers the live resource with this id in a project, or nil when there is none (archived counts as gone).
func (c *Client) FindSpace(ctx context.Context, projectID, id string) (*Space, error) {
	s, err := c.GetSpace(ctx, projectID, id)
	if err != nil || s == nil || s.ArchivedAt != nil {
		return nil, err
	}
	return s, nil
}

// Target names something of the organization the way cross-board settings take it:
// owner_id/project_id/space_id[/item_id].
func (c *Client) Target(ctx context.Context, parts ...string) (string, error) {
	me, err := c.Me(ctx)
	if err != nil {
		return "", err
	}
	s := me.Organization
	for _, p := range parts {
		s += "/" + p
	}
	return s, nil
}

// Boards

type Column struct {
	ID            string  `json:"id"`
	BoardID       string  `json:"board_id"`
	Name          string  `json:"name"`
	HideAfterDays *int64  `json:"hide_after_days"`
	ShowLatest    *int64  `json:"show_latest"`
	Done          bool    `json:"done"`
	WIPLimit      *int64  `json:"wip_limit"`
	ForwardTo     *string `json:"forward_to"`
	Version       Version `json:"version"`
}

type BoardSettings struct {
	Mode       string  `json:"mode"`
	SprintDays int64   `json:"sprint_days"`
	SprintNoun string  `json:"sprint_noun"`
	Backlog    *string `json:"backlog"`
	CardPrefix string  `json:"card_prefix"`
	Version    Version `json:"version"`
}

type FieldOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type Field struct {
	Key     string        `json:"key"`
	Kind    string        `json:"kind"`
	Name    string        `json:"name"`
	Builtin bool          `json:"builtin"`
	Enabled bool          `json:"enabled"`
	OnCard  bool          `json:"on_card"`
	Due     *bool         `json:"due"`
	Source  *string       `json:"source"`
	Options []FieldOption `json:"options"`
	Version Version       `json:"version"`
}

type Board struct {
	Settings BoardSettings `json:"settings"`
	Columns  []Column      `json:"columns"`
}

func scope(projectID, spaceID string, more map[string]any) map[string]any {
	args := map[string]any{"project_id": projectID, "space_id": spaceID}
	for k, v := range more {
		args[k] = v
	}
	return args
}

// GetBoard answers a board's settings and columns, leaving its cards out.
func (c *Client) GetBoard(ctx context.Context, projectID, boardID string) (*Board, error) {
	var b Board
	return &b, c.Call(ctx, "board_get", scope(projectID, boardID, map[string]any{"cards": false}), &b)
}

func (c *Client) ListFields(ctx context.Context, projectID, boardID string) ([]Field, error) {
	var out []Field
	return out, c.Call(ctx, "board_list_fields", scope(projectID, boardID, nil), &out)
}

// Calendars

type CalendarSettings struct {
	Color     string  `json:"color"`
	Timezone  *string `json:"timezone"`
	WeekStart int64   `json:"week_start"`
}

func (c *Client) GetCalendarSettings(ctx context.Context, projectID, calendarID string) (*CalendarSettings, error) {
	var out struct {
		Settings CalendarSettings `json:"settings"`
	}
	return &out.Settings, c.Call(ctx, "calendar_get", scope(projectID, calendarID, nil), &out)
}

// Files

// Folder is a folder of a files resource. Renaming or moving one gives it a new id; `line` is the id it was
// created with, the same through every change.
type Folder struct {
	ID       string  `json:"id"`
	ParentID *string `json:"parent_id"`
	Name     string  `json:"name"`
	Line     string  `json:"line"`
}

// Lineage is the id a folder was created with.
func (f Folder) Lineage() string {
	if f.Line != "" {
		return f.Line
	}
	return f.ID
}

// GetFileFolder answers a folder by its id now, or nil when no folder has it (a renamed or moved one has a new id).
func (c *Client) GetFileFolder(ctx context.Context, projectID, filesID, folderID string) (*Folder, error) {
	var f Folder
	err := c.Call(ctx, "file_get_folder", scope(projectID, filesID, map[string]any{"folder_id": folderID}), &f)
	if IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &f, nil
}

func (c *Client) ListFileFolders(ctx context.Context, projectID, filesID string) ([]Folder, error) {
	var out []Folder
	return out, c.Call(ctx, "file_list_folders", scope(projectID, filesID, nil), &out)
}

// Websites

type TemplateSummary struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Name string `json:"name"`
}

type Website struct {
	Name      string            `json:"name"`
	URL       string            `json:"url"`
	Domains   []string          `json:"domains"`
	Release   *string           `json:"release"`
	Templates []TemplateSummary `json:"templates"`
}

type Template struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Name string `json:"name"`
	Body string `json:"body"`
}

type Release struct {
	Release   string   `json:"release"`
	Unchanged bool     `json:"unchanged"`
	URL       string   `json:"url"`
	Domains   []string `json:"domains"`
}

func (c *Client) GetWebsite(ctx context.Context, projectID, websiteID string) (*Website, error) {
	var w Website
	return &w, c.Call(ctx, "website_get", scope(projectID, websiteID, nil), &w)
}

// Domains

type DNSRecord struct {
	ID       string  `json:"id"`
	Domain   string  `json:"domain"`
	Type     string  `json:"type"`
	Name     string  `json:"name"`
	Value    string  `json:"value"`
	Priority *int64  `json:"priority"`
	Weight   *int64  `json:"weight"`
	Port     *int64  `json:"port"`
	Managed  *string `json:"managed"`
}

type Domain struct {
	Domain            string   `json:"domain"`
	Status            string   `json:"status"`
	Hosted            bool     `json:"hosted"`
	ExpiresAt         *string  `json:"expires_at"`
	AutoRenew         bool     `json:"auto_renew"`
	Locked            bool     `json:"locked"`
	Privacy           bool     `json:"privacy"`
	Nameservers       []string `json:"nameservers"`
	CustomNameservers bool     `json:"custom_nameservers"`
	FolderID          *string  `json:"folder_id"`
	Error             string   `json:"error"`
	Verification      *struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	} `json:"verification"`
	Mail              *string       `json:"mail"`
	Records           []DNSRecord   `json:"records"`
	CertificateChoice string        `json:"certificate_choice"`
	CertificateID     *string       `json:"certificate_id"`
	Certificates      []Certificate `json:"certificates"`
}

// Certificate is a certificate of a domains resource, without its PEM.
type Certificate struct {
	ID        string   `json:"id"`
	Domain    string   `json:"domain"`
	SANs      []string `json:"sans"`
	Status    string   `json:"status"` // pending, issued, failed, expired
	Authority string   `json:"authority"`
	Renewing  bool     `json:"renewing"`
	IssuedAt  *string  `json:"issued_at"`
	ExpiresAt *string  `json:"expires_at"`
	Error     string   `json:"error"`
}

// RecordWritten is what adding or updating a record answers: the record written, with its id, and the zone.
type RecordWritten struct {
	Record       DNSRecord   `json:"record"`
	Disconnected *string     `json:"disconnected"`
	Records      []DNSRecord `json:"records"`
}

type DomainFolder struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	ParentID *string `json:"parent_id"`
}

type Contact struct {
	FirstName  string `json:"first_name"`
	LastName   string `json:"last_name"`
	OrgName    string `json:"org_name"`
	Email      string `json:"email"`
	Phone      string `json:"phone"`
	Address1   string `json:"address1"`
	Address2   string `json:"address2"`
	City       string `json:"city"`
	State      string `json:"state"`
	PostalCode string `json:"postal_code"`
	Country    string `json:"country"`
}

type ContactRole struct {
	Own     bool     `json:"own"`
	Contact *Contact `json:"contact"`
}

type DomainList struct {
	Domains  []Domain                `json:"domains"`
	Folders  []DomainFolder          `json:"folders"`
	Contacts map[string]*ContactRole `json:"contacts"`
}

func (c *Client) GetDomain(ctx context.Context, projectID, domainsID, domain string) (*Domain, error) {
	var d Domain
	return &d, c.Call(ctx, "domain_get", scope(projectID, domainsID, map[string]any{"domain": domain}), &d)
}

func (c *Client) ListDomains(ctx context.Context, projectID, domainsID string) (*DomainList, error) {
	var l DomainList
	return &l, c.Call(ctx, "domain_list", scope(projectID, domainsID, nil), &l)
}

// Scope builds the arguments of a tool on one resource of a project.
func Scope(projectID, spaceID string, more map[string]any) map[string]any {
	return scope(projectID, spaceID, more)
}

// MustKind fails unless a resource is the kind a Terraform resource manages.
func MustKind(s *Space, kind string) error {
	if s != nil && s.Kind != kind {
		return fmt.Errorf("resource %s is a %s, not a %s", s.ID, s.Kind, kind)
	}
	return nil
}
