package hetznertest

import (
	"net/http"
	"strings"

	"github.com/hetznercloud/hcloud-go/v2/hcloud/schema"
)

func (s *Server) serveOverviewRoutes(w http.ResponseWriter, r *http.Request, proj *Project) bool {
	if r.Method != http.MethodGet {
		return false
	}
	path := r.URL.Path
	if s.tryFail(w, r.Method, path) {
		return true
	}
	ov := overviewOf(proj)
	switch path {
	case "/volumes":
		listPaged(w, r, ov.Volumes, "volumes")
		return true
	case "/images":
		s.listImages(w, r, ov)
		return true
	case "/firewalls":
		listPaged(w, r, ov.Firewalls, "firewalls")
		return true
	case "/networks":
		listPaged(w, r, ov.Networks, "networks")
		return true
	case "/load_balancers":
		listPaged(w, r, ov.LoadBalancers, "load_balancers")
		return true
	case "/primary_ips":
		listPaged(w, r, ov.PrimaryIPs, "primary_ips")
		return true
	case "/floating_ips":
		listPaged(w, r, ov.FloatingIPs, "floating_ips")
		return true
	case "/pricing":
		writeJSON(w, http.StatusOK, schema.PricingGetResponse{Pricing: ov.Pricing})
		return true
	default:
		return false
	}
}

func (s *Server) tryFail(w http.ResponseWriter, method, path string) bool {
	if s.consumeFail(method, path) {
		s.writeConfiguredFail(w, method, path)
		return true
	}
	return false
}

func overviewOf(proj *Project) OverviewData {
	if proj == nil || proj.Overview == nil {
		return OverviewData{Pricing: DefaultOverviewPricing()}
	}
	return *proj.Overview
}

func listPaged[T any](w http.ResponseWriter, r *http.Request, items []T, key string) {
	page, perPage := pageParams(r)
	meta := paginateSlice(page, perPage, len(items))
	start := (page - 1) * perPage
	if start > len(items) {
		start = len(items)
	}
	end := start + perPage
	if end > len(items) {
		end = len(items)
	}
	writeJSON(w, http.StatusOK, map[string]any{key: items[start:end], "meta": meta})
}

func (s *Server) listImages(w http.ResponseWriter, r *http.Request, ov OverviewData) {
	want := r.URL.Query()["type"]
	filtered := make([]schema.Image, 0, len(ov.Images))
	for _, img := range ov.Images {
		if len(want) > 0 && !imageTypeAllowed(img.Type, want) {
			continue
		}
		filtered = append(filtered, img)
	}
	listPaged(w, r, filtered, "images")
}

func imageTypeAllowed(typ string, allowed []string) bool {
	for _, a := range allowed {
		if strings.EqualFold(typ, a) {
			return true
		}
	}
	return false
}

func paginateSlice(page, perPage, total int) map[string]any {
	last := 1
	if perPage > 0 && total > 0 {
		last = (total + perPage - 1) / perPage
	}
	next := 0
	if page*perPage < total {
		next = page + 1
	}
	return map[string]any{
		"pagination": map[string]any{
			"page":          page,
			"per_page":      perPage,
			"previous_page": max(1, page-1),
			"next_page":     next,
			"last_page":     last,
			"total_entries": total,
		},
	}
}
