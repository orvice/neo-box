package hetznertest

import (
	"net/http"
	"strings"
	"time"

	"github.com/hetznercloud/hcloud-go/v2/hcloud/schema"
)

func (s *Server) listPricing(w http.ResponseWriter, proj *Project) {
	p := projectPricing(proj)
	writeJSON(w, http.StatusOK, schema.PricingGetResponse{Pricing: p})
}

func (s *Server) listVolumes(w http.ResponseWriter, r *http.Request, proj *Project) {
	if len(proj.Volumes) == 0 && proj.Overview != nil {
		listPaged(w, r, proj.Overview.Volumes, "volumes")
		return
	}
	page, perPage := pageParams(r)
	items := proj.Volumes
	start, end, meta := slicePage(page, perPage, len(items))
	out := make([]schema.Volume, 0, end-start)
	for _, v := range items[start:end] {
		loc := DefaultLocation(v.Location)
		out = append(out, schema.Volume{
			ID: v.ID, Name: v.Name, Status: v.Status, Server: v.ServerID,
			Location: loc, Size: v.Size, Format: v.Format, Labels: v.Labels,
			LinuxDevice: v.LinuxDevice, Created: time.Now().UTC(),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"volumes": out, "meta": meta})
}

func (s *Server) listImages(w http.ResponseWriter, r *http.Request, proj *Project, token string) {
	types := r.URL.Query()["type"]
	s.recordImageListTypes(token, types)

	if len(proj.Images) == 0 && proj.Overview != nil {
		ov := overviewOf(proj)
		filtered := make([]schema.Image, 0, len(ov.Images))
		for _, img := range ov.Images {
			if imageTypeAllowed(img.Type, types) {
				filtered = append(filtered, img)
			}
		}
		listPaged(w, r, filtered, "images")
		return
	}

	page, perPage := pageParams(r)
	var filtered []ImageFixture
	for _, img := range proj.Images {
		if !imageTypeAllowed(img.Type, types) {
			continue
		}
		filtered = append(filtered, img)
	}
	start, end, meta := slicePage(page, perPage, len(filtered))
	out := make([]schema.Image, 0, end-start)
	for _, img := range filtered[start:end] {
		name := img.Name
		created := img.Created
		if created.IsZero() {
			created = time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
		}
		isz := img.ImageSize
		out = append(out, schema.Image{
			ID: img.ID, Name: &name, Description: img.Description, Type: img.Type,
			ImageSize: &isz, DiskSize: img.DiskSize, Created: &created,
			CreatedFrom: img.CreatedFrom, Status: img.Status, Labels: img.Labels,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"images": out, "meta": meta})
}

func imageTypeAllowed(typ string, allowed []string) bool {
	if len(allowed) == 0 {
		return typ == "snapshot" || typ == "backup"
	}
	for _, a := range allowed {
		if strings.EqualFold(typ, a) {
			return true
		}
	}
	return false
}

func (s *Server) recordImageListTypes(token string, types []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.imageListTypes == nil {
		s.imageListTypes = make(map[string][]string)
	}
	cp := append([]string(nil), types...)
	s.imageListTypes[token] = cp
}

// LastImageListTypes returns type query values from the latest GET /images for token.
func (s *Server) LastImageListTypes(token string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.imageListTypes[token]...)
}

func (s *Server) listFirewalls(w http.ResponseWriter, r *http.Request, proj *Project) {
	if len(proj.Firewalls) == 0 && proj.Overview != nil {
		listPaged(w, r, proj.Overview.Firewalls, "firewalls")
		return
	}
	page, perPage := pageParams(r)
	items := proj.Firewalls
	start, end, meta := slicePage(page, perPage, len(items))
	out := make([]schema.Firewall, 0, end-start)
	for _, fw := range items[start:end] {
		out = append(out, schema.Firewall{
			ID: fw.ID, Name: fw.Name, Labels: fw.Labels,
			Rules: fw.Rules, AppliedTo: fw.AppliedTo,
			Created: time.Now().UTC(),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"firewalls": out, "meta": meta})
}

func (s *Server) listNetworks(w http.ResponseWriter, r *http.Request, proj *Project) {
	if len(proj.Networks) == 0 && proj.Overview != nil {
		listPaged(w, r, proj.Overview.Networks, "networks")
		return
	}
	page, perPage := pageParams(r)
	items := proj.Networks
	start, end, meta := slicePage(page, perPage, len(items))
	out := make([]schema.Network, 0, end-start)
	for _, n := range items[start:end] {
		out = append(out, schema.Network{
			ID: n.ID, Name: n.Name, IPRange: n.IPRange, Subnets: n.Subnets,
			Routes: n.Routes, Servers: n.Servers, Labels: n.Labels,
			Created: time.Now().UTC(),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"networks": out, "meta": meta})
}

func (s *Server) listLoadBalancers(w http.ResponseWriter, r *http.Request, proj *Project) {
	if len(proj.LoadBalancers) == 0 && proj.Overview != nil {
		listPaged(w, r, overviewOf(proj).LoadBalancers, "load_balancers")
		return
	}
	page, perPage := pageParams(r)
	items := proj.LoadBalancers
	start, end, meta := slicePage(page, perPage, len(items))
	out := make([]schema.LoadBalancer, 0, end-start)
	for _, lb := range items[start:end] {
		out = append(out, lb.LB)
	}
	writeJSON(w, http.StatusOK, map[string]any{"load_balancers": out, "meta": meta})
}

func (s *Server) listPrimaryIPs(w http.ResponseWriter, r *http.Request, proj *Project) {
	if len(proj.PrimaryIPs) == 0 && proj.Overview != nil {
		listPaged(w, r, proj.Overview.PrimaryIPs, "primary_ips")
		return
	}
	page, perPage := pageParams(r)
	items := proj.PrimaryIPs
	start, end, meta := slicePage(page, perPage, len(items))
	out := make([]schema.PrimaryIP, 0, end-start)
	for _, ip := range items[start:end] {
		out = append(out, ip.IP)
	}
	writeJSON(w, http.StatusOK, map[string]any{"primary_ips": out, "meta": meta})
}

func (s *Server) listFloatingIPs(w http.ResponseWriter, r *http.Request, proj *Project) {
	if len(proj.FloatingIPs) == 0 && proj.Overview != nil {
		listPaged(w, r, proj.Overview.FloatingIPs, "floating_ips")
		return
	}
	page, perPage := pageParams(r)
	items := proj.FloatingIPs
	start, end, meta := slicePage(page, perPage, len(items))
	out := make([]schema.FloatingIP, 0, end-start)
	for _, ip := range items[start:end] {
		out = append(out, ip.IP)
	}
	writeJSON(w, http.StatusOK, map[string]any{"floating_ips": out, "meta": meta})
}

func slicePage(page, perPage, total int) (start, end int, meta map[string]any) {
	start = (page - 1) * perPage
	if start > total {
		start = total
	}
	end = start + perPage
	if end > total {
		end = total
	}
	next := 0
	last := 1
	if end < total {
		next = page + 1
		if perPage > 0 {
			last = (total + perPage - 1) / perPage
		}
	}
	meta = map[string]any{
		"pagination": map[string]any{
			"page": page, "per_page": perPage,
			"previous_page": max(1, page-1), "next_page": next, "last_page": last,
			"total_entries": total,
		},
	}
	return start, end, meta
}
