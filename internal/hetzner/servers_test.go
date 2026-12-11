package hetzner

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

)

func TestListServersAll_readsDatacenterFromAPIJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/servers" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"servers": []map[string]any{
				{
					"id": 1, "name": "web", "status": "running",
					"server_type": map[string]any{"name": "cx11", "cores": 1, "memory": 2, "disk": 20},
					"location":    map[string]any{"name": "fsn1", "description": "Falkenstein DC Park"},
					"datacenter":  map[string]any{"name": "fsn1-dc14", "description": "Falkenstein 1 virtual DC 14"},
					"public_net":  map[string]any{"ipv4": map[string]any{"ip": ""}, "ipv6": map[string]any{"ip": ""}},
					"private_net": []any{},
				},
			},
			"meta": map[string]any{"pagination": map[string]any{"page": 1, "per_page": 50, "next_page": nil, "last_page": 1, "total_entries": 1}},
		})
	}))
	t.Cleanup(srv.Close)

	c, err := New(Options{Endpoint: srv.URL, Token: "tok"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	items, err := ListServersAll(context.Background(), c)
	if err != nil {
		t.Fatalf("ListServersAll: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("servers: %d", len(items))
	}
	if items[0].Server == nil || items[0].Server.Name != "web" {
		t.Fatalf("server: %+v", items[0].Server)
	}
	if items[0].DatacenterName != "fsn1-dc14" {
		t.Fatalf("datacenter: got %q want fsn1-dc14", items[0].DatacenterName)
	}
	if items[0].Server.Location == nil || items[0].Server.Location.Description != "Falkenstein DC Park" {
		t.Fatalf("location description: %+v", items[0].Server.Location)
	}
}

func TestGetServer_readsDatacenterFromAPIJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/servers/42" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"server": map[string]any{
				"id": 42, "name": "db", "status": "running",
				"server_type": map[string]any{"name": "cx11", "cores": 1, "memory": 2, "disk": 20},
				"location":    map[string]any{"name": "nbg1"},
				"datacenter":  map[string]any{"name": "nbg1-dc3"},
				"public_net":  map[string]any{"ipv4": map[string]any{"ip": ""}, "ipv6": map[string]any{"ip": ""}},
			},
		})
	}))
	t.Cleanup(srv.Close)

	c, err := New(Options{Endpoint: srv.URL, Token: "tok"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	item, err := GetServer(context.Background(), c, 42)
	if err != nil {
		t.Fatalf("GetServer: %v", err)
	}
	if item.DatacenterName != "nbg1-dc3" {
		t.Fatalf("datacenter: %q", item.DatacenterName)
	}
}
