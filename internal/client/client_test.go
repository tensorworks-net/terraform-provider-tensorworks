package client

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// a fake MCP endpoint answering each tool from a table, as JSON or as one SSE event (which the real one sends)
func fake(t *testing.T, sse bool, answers map[string]struct {
	text    string
	isError bool
}) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req struct {
			ID     int64 `json:"id"`
			Params struct {
				Name string `json:"name"`
			} `json:"params"`
		}
		_ = json.Unmarshal(body, &req)
		a, ok := answers[req.Params.Name]
		if !ok {
			t.Errorf("unexpected tool %q", req.Params.Name)
		}
		out, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{"isError": a.isError, "content": []any{map[string]any{"type": "text", "text": a.text}}}})
		if sse {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("event: message\ndata: " + string(out) + "\n\n"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(out)
	}))
}

func TestCallDecodesJSONAndEventStreams(t *testing.T) {
	for _, sse := range []bool{false, true} {
		srv := fake(t, sse, map[string]struct {
			text    string
			isError bool
		}{"whoami": {text: `{"user_id":"u1","organization":"o1","id":"a1","name":"TF","access":"full"}`}})
		c := New(srv.URL, "", "test")
		me, err := c.Me(context.Background())
		if err != nil || me.Organization != "o1" || me.UserID != "u1" || me.Access != "full" {
			t.Errorf("sse=%v: got %+v, %v", sse, me, err)
		}
		srv.Close()
	}
}

func TestToolErrors(t *testing.T) {
	srv := fake(t, true, map[string]struct {
		text    string
		isError bool
	}{
		"list_spaces":         {text: "Project not found.", isError: true},
		"board_delete_column": {text: "Delete an empty column.", isError: true},
	})
	defer srv.Close()
	c := New(srv.URL, "", "test")
	err := c.Call(context.Background(), "list_spaces", map[string]any{"project_id": "p"}, nil)
	if !IsNotFound(err) {
		t.Errorf("want not found, got %v", err)
	}
	err = c.Call(context.Background(), "board_delete_column", nil, nil)
	var te *ToolError
	if !errors.As(err, &te) || IsNotFound(err) || te.Message != "Delete an empty column." {
		t.Errorf("want a plain tool error, got %v", err)
	}
}

func TestHTTPErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNotFound) }))
	defer srv.Close()
	err := New(srv.URL, "", "test").Call(context.Background(), "project_create", nil, nil)
	var he *HTTPError
	if !errors.As(err, &he) || he.Status != 404 {
		t.Errorf("want HTTP 404, got %v", err)
	}
}

func TestOnlyReadsAreRetried(t *testing.T) {
	for tool, want := range map[string]bool{"list_projects": true, "board_get": true, "domain_search": true, "whoami": true, "project_create": false, "domain_add_dns_record": false, "website_publish": false} {
		if isRead(tool) != want {
			t.Errorf("isRead(%q) = %v", tool, !want)
		}
	}
}

func TestChargingCallsAreRefused(t *testing.T) {
	var sent int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent++
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"{}"}]}}`))
	}))
	defer srv.Close()
	c := New(srv.URL, "", "test")
	for _, call := range []struct {
		tool    string
		args    map[string]any
		charged bool
	}{
		{"domain_register", map[string]any{"domain": "example.com"}, true},
		{"domain_renew", nil, true},
		{"domain_transfer", nil, true},
		{"phone_buy", nil, true},
		{"domain_update", map[string]any{"auto_renew": true}, true},
		{"domain_update", map[string]any{"auto_renew": false, "locked": true}, false},
		{"domain_order_certificate", map[string]any{"authority": "opensrs"}, true},
		{"domain_order_certificate", map[string]any{"host": "example.com"}, false},
		{"domain_search", map[string]any{"query": "example"}, false},
		{"team_invite", map[string]any{"emails": []string{"dana@example.com"}}, true},
		{"team_set_access", map[string]any{"collaborator_id": "x"}, false},
	} {
		before := sent
		err := c.Call(context.Background(), call.tool, call.args, nil)
		var ec *ErrCharges
		if got := errors.As(err, &ec); got != call.charged {
			t.Errorf("%s %v: refused = %v, want %v (err %v)", call.tool, call.args, got, call.charged, err)
		}
		if call.charged && sent != before {
			t.Errorf("%s was sent although refused", call.tool)
		}
	}
}

// A refusal's code comes from _meta, and is what IsNotFound and IsConflict read (whatever the sentence says).
func TestErrorCodes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"isError":true,"_meta":{"net.tensorworks/error":"conflict"},"content":[{"type":"text","text":"Something not found changed meanwhile."}]}}`))
	}))
	defer srv.Close()
	err := New(srv.URL, "", "test").Call(context.Background(), "project_rename", nil, nil)
	if !IsConflict(err) || IsNotFound(err) || CodeOf(err) != CodeConflict {
		t.Errorf("want a conflict, got %v (code %q)", err, CodeOf(err))
	}
}

// A call refused before any tool ran does not say that what it asked about is gone, though its sentence has "not found".
func TestAnUnknownToolIsNoMissingThing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"error":{"code":-32602,"message":"Tool get_space not found"}}`))
	}))
	defer srv.Close()
	c := New(srv.URL, "", "test")
	if space, err := c.GetSpace(context.Background(), "p", "s"); err == nil || IsNotFound(err) {
		t.Errorf("want an error that is not a missing resource, got %+v, %v", space, err)
	}
}

// A write is sent with an Idempotency-Key, the same on each attempt, and so is retried after a 5xx or a 429
// (waiting as Retry-After says); a read is sent without one.
func TestWritesRetryUnderOneKey(t *testing.T) {
	var keys []string
	var times []time.Time
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		keys = append(keys, r.Header.Get("Idempotency-Key"))
		times = append(times, time.Now())
		switch len(keys) {
		case 1:
			w.WriteHeader(http.StatusBadGateway)
		case 2:
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"{\"id\":\"p1\"}"}]}}`))
		}
	}))
	defer srv.Close()
	c := New(srv.URL, "", "test")
	var out struct{ ID string }
	if err := c.Call(context.Background(), "project_create", map[string]any{"name": "X"}, &out); err != nil || out.ID != "p1" {
		t.Fatalf("got %+v, %v", out, err)
	}
	if len(keys) != 3 || keys[0] == "" || keys[0] != keys[1] || keys[1] != keys[2] {
		t.Errorf("want one key on three attempts, got %q", keys)
	}
	if waited := times[2].Sub(times[1]); waited < time.Second {
		t.Errorf("Retry-After: 1 was not waited for (%s)", waited)
	}
	keys = nil
	if err := c.Call(context.Background(), "project_create", map[string]any{"name": "Y"}, &out); err != nil {
		t.Fatal(err)
	}
	keys = nil
	_ = c.Call(context.Background(), "list_projects", nil, nil)
	if len(keys) == 0 || keys[0] != "" {
		t.Errorf("a read was sent with a key: %q", keys)
	}
}

// Two calls of the same write are two calls: each has a key of its own.
func TestEachWriteHasItsOwnKey(t *testing.T) {
	var keys []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		keys = append(keys, r.Header.Get("Idempotency-Key"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"{}"}]}}`))
	}))
	defer srv.Close()
	c := New(srv.URL, "", "test")
	for range 2 {
		_ = c.Call(context.Background(), "board_add_column", map[string]any{"name": "Same"}, nil)
	}
	if len(keys) != 2 || keys[0] == keys[1] {
		t.Errorf("want two keys, got %q", keys)
	}
}
