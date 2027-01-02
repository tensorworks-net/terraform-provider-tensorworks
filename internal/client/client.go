// Package client calls the Tensorworks General API: an MCP server spoken to as plain JSON-RPC over HTTPS.
// Each call is one stateless POST of `tools/call`; a tool answers one text item holding JSON.
package client

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// DefaultEndpoint is production's MCP endpoint, used with an agent token or an OAuth access token.
const DefaultEndpoint = "https://tensorworks.net/mcp"

// AgentTokenPrefix starts an agent's own token, sent as a bearer like an OAuth access token but lasting until
// revoked. An agent link's secret is one too, with the prefix put in front.
const AgentTokenPrefix = "twa_"

// Client calls tools as one agent. With an agent link the link itself is the credential (no header);
// with an agent token or an OAuth access token it goes in Authorization.
type Client struct {
	endpoint  string
	token     string
	userAgent string
	http      *http.Client
	ids       atomic.Int64

	whoamiOnce sync.Once
	whoami     *Whoami
	whoamiErr  error
}

func New(endpoint, token, userAgent string) *Client {
	return &Client{endpoint: endpoint, token: token, userAgent: userAgent, http: &http.Client{Timeout: 90 * time.Second}}
}

// ErrorKey is where a refusal's code is, in the result's _meta.
const ErrorKey = "net.tensorworks/error"

// The codes a refusal carries: a program branches on these, never on the sentence beside them.
const (
	CodeNotFound    = "not_found"    // it does not exist, or this agent may not see it (answered alike)
	CodeForbidden   = "forbidden"    // seen, but not this agent's to change
	CodeInvalid     = "invalid"      // the arguments
	CodeConflict    = "conflict"     // changed since it was read (if_version), or something is in the way
	CodeLimit       = "limit"        // the plan's
	CodePayment     = "payment"      // a card
	CodeRateLimited = "rate_limited" // try again later
	CodeBusy        = "busy"         // try again in a moment (a call with the same idempotency key still running)
	CodeInternal    = "internal"     // the server's fault
)

// ToolError is a tool's refusal (`isError: true`), with its code (empty from a server too old to send one).
type ToolError struct {
	Tool    string
	Code    string
	Message string
}

func (e *ToolError) Error() string { return fmt.Sprintf("%s: %s", e.Tool, e.Message) }

// CodeOf answers a refusal's code, or "" for any other error.
func CodeOf(err error) string {
	var te *ToolError
	if !errors.As(err, &te) {
		return ""
	}
	if te.Code != "" {
		return te.Code
	}
	// (a server from before error codes: what its sentences said)
	m := strings.ToLower(te.Message)
	if strings.Contains(m, "not found") || strings.Contains(m, "no such") {
		return CodeNotFound
	}
	return ""
}

// IsNotFound reports whether a tool refused because what it names does not exist (or this agent may not see it,
// which the API answers alike).
func IsNotFound(err error) bool { return CodeOf(err) == CodeNotFound }

// IsConflict reports a refusal because the thing changed since it was read, or something is in its way.
func IsConflict(err error) bool { return CodeOf(err) == CodeConflict }

// HTTPError is a request the endpoint refused outright (401 token, 404 agent link, 403 host).
type HTTPError struct {
	Status int
	Body   string
}

func (e *HTTPError) Error() string {
	switch e.Status {
	case 401:
		return "tensorworks: the token is missing, invalid, expired or revoked (401)"
	case 404:
		return "tensorworks: the agent link is invalid, or its agent was removed (404)"
	case 403:
		return "tensorworks: the endpoint refused this host name (403 " + strings.TrimSpace(e.Body) + ")"
	}
	return fmt.Sprintf("tensorworks: HTTP %d: %s", e.Status, strings.TrimSpace(e.Body))
}

type rpcRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int64  `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params"`
}

type rpcResponse struct {
	Result *struct {
		IsError bool           `json:"isError"`
		Meta    map[string]any `json:"_meta"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	} `json:"result"`
	Error *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// Reads are safe to send again after a dropped connection or a 5xx. Writes are sent with an Idempotency-Key, the
// same on every attempt, so the server makes one however many times it is sent: they are retried too.
func isRead(tool string) bool {
	for _, p := range []string{"whoami", "list_", "_get", "_list", "_search", "_quote", "_export"} {
		if strings.HasPrefix(tool, p) || strings.Contains(tool, p) {
			return true
		}
	}
	return false
}

// ErrCharges refuses a call that would spend the organization's money. The provider never buys, renews or
// transfers anything, nor turns on what is charged for later, so no plan can bill anyone.
type ErrCharges struct{ Tool string }

func (e *ErrCharges) Error() string {
	return fmt.Sprintf("%s would be charged for, and the provider never spends the organization’s money: do it in the app", e.Tool)
}

// charges reports whether a call would be billed, now or later.
func charges(tool string, args map[string]any) bool {
	switch tool {
	case "domain_register", "domain_renew", "domain_transfer", "phone_buy":
		return true
	case "team_invite": // people who join are seats, which Pro past its included ones and Enterprise bill
		return true
	case "domain_update": // auto_renew charges a month before the domain expires; turning it off is fine
		return args["auto_renew"] == true
	case "domain_order_certificate": // Let's Encrypt is free; a certificate from OpenSRS is bought
		return args["authority"] == "opensrs"
	}
	return false
}

// Call runs a tool with args and decodes its JSON answer into out (nil to ignore it). Nil values in args are
// sent as JSON null, so leave a key out to leave a setting as it is. A call that would be charged for is refused
// before anything is sent.
func (c *Client) Call(ctx context.Context, tool string, args map[string]any, out any) error {
	if args == nil {
		args = map[string]any{}
	}
	if charges(tool, args) {
		return &ErrCharges{Tool: tool}
	}
	key := ""
	if !isRead(tool) {
		key = newKey()
	}
	const attempts = 5
	var err error
	var wait time.Duration
	for i := 0; i < attempts; i++ {
		if i > 0 {
			if wait == 0 {
				wait = time.Duration(1<<i) * 250 * time.Millisecond
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(wait):
			}
		}
		var retry bool
		retry, wait, err = c.call(ctx, tool, args, key, out)
		if err == nil || !retry {
			return err
		}
	}
	return err
}

// an Idempotency-Key: random, so two calls of the same tool with the same arguments are two calls
func newKey() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return "tf-" + hex.EncodeToString(b)
}

// the wait a 429 asks for (Retry-After, in seconds), at most a minute
func retryAfter(res *http.Response) time.Duration {
	n, err := strconv.Atoi(strings.TrimSpace(res.Header.Get("Retry-After")))
	if err != nil || n <= 0 {
		return 0
	}
	return time.Duration(min(n, 60)) * time.Second
}

func (c *Client) call(ctx context.Context, tool string, args map[string]any, key string, out any) (retry bool, wait time.Duration, err error) {
	body, err := json.Marshal(rpcRequest{JSONRPC: "2.0", ID: c.ids.Add(1), Method: "tools/call", Params: map[string]any{"name": tool, "arguments": args}})
	if err != nil {
		return false, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return false, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("User-Agent", c.userAgent)
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return true, 0, fmt.Errorf("tensorworks: %s: %w", tool, err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 64<<20))
	if err != nil {
		return true, 0, fmt.Errorf("tensorworks: %s: reading the answer: %w", tool, err)
	}
	if res.StatusCode != http.StatusOK {
		return res.StatusCode >= 500 || res.StatusCode == 429, retryAfter(res), &HTTPError{Status: res.StatusCode, Body: string(raw)}
	}
	raw = unwrapEventStream(raw)
	var rpc rpcResponse
	if err := json.Unmarshal(raw, &rpc); err != nil {
		return false, 0, fmt.Errorf("tensorworks: %s: unreadable answer: %w", tool, err)
	}
	if rpc.Error != nil {
		// (the call was refused before any tool ran: "Tool x not found" says nothing of the thing asked about, which
		// read as not_found would be dropped from the state)
		return false, 0, &ToolError{Tool: tool, Code: CodeInvalid, Message: rpc.Error.Message}
	}
	if rpc.Result == nil || len(rpc.Result.Content) == 0 {
		return false, 0, fmt.Errorf("tensorworks: %s: empty answer", tool)
	}
	text := rpc.Result.Content[0].Text
	if rpc.Result.IsError {
		code, _ := rpc.Result.Meta[ErrorKey].(string)
		// busy and rate_limited pass; so does internal, for a write whose key makes trying again safe
		again := code == CodeBusy || code == CodeRateLimited || code == CodeInternal && (key != "" || isRead(tool))
		return again, 0, &ToolError{Tool: tool, Code: code, Message: text}
	}
	if out == nil {
		return false, 0, nil
	}
	if err := json.Unmarshal([]byte(text), out); err != nil {
		return false, 0, fmt.Errorf("tensorworks: %s: unexpected answer %q: %w", tool, truncate(text, 300), err)
	}
	return false, 0, nil
}

// The endpoint answers JSON, but Streamable HTTP lets a server answer one SSE event instead.
func unwrapEventStream(raw []byte) []byte {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] == '{' || trimmed[0] == '[' {
		return raw
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, "data:") {
			return []byte(strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		}
	}
	return raw
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// Whoami is the agent the credential names, the account it acts for, and the organization it works in.
type Whoami struct {
	Organization string `json:"organization"`
	UserID       string `json:"user_id"`
	ID           string `json:"id"`
	Name         string `json:"name"`
	Access       string `json:"access"`
}

// Me answers whoami once per provider run (the organization id makes the owner_id/project_id/space_id/... targets
// some tools take).
func (c *Client) Me(ctx context.Context) (*Whoami, error) {
	c.whoamiOnce.Do(func() {
		var w Whoami
		c.whoamiErr = c.Call(ctx, "whoami", nil, &w)
		if c.whoamiErr == nil {
			c.whoami = &w
		}
	})
	return c.whoami, c.whoamiErr
}
