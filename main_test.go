package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestWorkspaceLocalSession(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	const origin = "http://127.0.0.1:12345"
	w := &workspace{ctx: ctx, sessions: make(map[string]*session)}
	handler := w.handler(origin)
	request := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, origin+path, strings.NewReader(body))
		r.Header.Set("X-KryoTerm", "workspace")
		result := httptest.NewRecorder()
		handler.ServeHTTP(result, r)
		return result
	}

	script := request("GET", "/workspace.js", "")
	if script.Code != http.StatusOK || !strings.Contains(script.Body.String(), "initialize()") {
		t.Fatal("embedded workspace script missing")
	}
	for _, path := range []string{"/vendor/xterm.js", "/vendor/xterm.css", "/vendor/addon-fit.js", "/files.js"} {
		if asset := request("GET", path, ""); asset.Code != http.StatusOK || asset.Body.Len() == 0 {
			t.Fatalf("embedded asset missing: %s", path)
		}
	}
	rejected := httptest.NewRequest("POST", origin+"/api/sessions", nil)
	denied := httptest.NewRecorder()
	handler.ServeHTTP(denied, rejected)
	if denied.Code != http.StatusForbidden {
		t.Fatalf("unmarked request got status %d", denied.Code)
	}
	invalid := request("POST", "/api/sessions", `{"destination":"-oProxyCommand=anything"}`)
	if invalid.Code != http.StatusBadRequest {
		t.Fatalf("invalid destination got status %d", invalid.Code)
	}
	created := request("POST", "/api/sessions", "{}")
	var info sessionInfo
	if created.Code != http.StatusOK || json.Unmarshal(created.Body.Bytes(), &info) != nil || info.ID == "" {
		t.Fatalf("create failed: %s", created.Body)
	}
	path := "/api/sessions/" + info.ID
	enter := "\n"
	if info.Interactive {
		enter = "\r"
	}
	sent := request("POST", path, "echo kryoterm-local-smoke"+enter+"exit"+enter)
	if sent.Code != http.StatusNoContent {
		t.Fatalf("send failed: %s", sent.Body)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		result := request("GET", path, "")
		var snapshot struct {
			Output []byte
			Closed bool
		}
		if err := json.Unmarshal(result.Body.Bytes(), &snapshot); err != nil {
			t.Fatal(err)
		}
		if snapshot.Closed {
			if !strings.Contains(string(snapshot.Output), "kryoterm-local-smoke") {
				t.Fatalf("expected command output, got %q", snapshot.Output)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("shell did not exit")
		}
		time.Sleep(20 * time.Millisecond)
	}
	reconnected := request("POST", path+"/reconnect", "")
	var next sessionInfo
	if reconnected.Code != http.StatusOK || json.Unmarshal(reconnected.Body.Bytes(), &next) != nil || next.ID == "" || next.ID == info.ID {
		t.Fatalf("reconnect failed: %s", reconnected.Body)
	}
	if result := request("DELETE", "/api/sessions/"+next.ID, ""); result.Code != http.StatusNoContent {
		t.Fatalf("delete reconnected session got status %d", result.Code)
	}
	if result := request("DELETE", path, ""); result.Code != http.StatusNoContent {
		t.Fatalf("delete got status %d", result.Code)
	}
	if result := request("GET", path, ""); result.Code != http.StatusNotFound {
		t.Fatalf("deleted session got status %d", result.Code)
	}
}

func TestWorkspaceOutputCursor(t *testing.T) {
	const origin = "http://127.0.0.1:12345"
	s := &session{offset: 100, output: []byte("hello")}
	w := &workspace{sessions: map[string]*session{"example": s}}
	r := httptest.NewRequest("GET", origin+"/api/sessions/example?after=102", nil)
	r.Header.Set("X-KryoTerm", "workspace")
	response := httptest.NewRecorder()
	w.handler(origin).ServeHTTP(response, r)
	var snapshot struct {
		Offset int64
		Next   int64
		Output []byte
	}
	if err := json.NewDecoder(response.Body).Decode(&snapshot); err != nil && err != io.EOF {
		t.Fatal(err)
	}
	if snapshot.Offset != 102 || snapshot.Next != 105 || string(snapshot.Output) != "llo" {
		t.Fatalf("unexpected snapshot: %+v", snapshot)
	}
}
