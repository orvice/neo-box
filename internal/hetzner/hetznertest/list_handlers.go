package hetznertest

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/hetznercloud/hcloud-go/v2/hcloud/schema"
)

func (s *Server) listPricing(w http.ResponseWriter, proj *Project) {
	p := DefaultPricing()
	if proj.Pricing != nil {
		p = *proj.Pricing
	}
	writeJSON(w, http.StatusOK, schema.PricingGetResponse{Pricing: p})
}

func (s *Server) listVolumes(w http.ResponseWriter, r *http.Request, proj *Project) {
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
		if a == typ {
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
	page, perPage := pageParams(r)
	items := proj.FloatingIPs
	start, end, meta := slicePage(page, perPage, len(items))
	out := make([]schema.FloatingIP, 0, end-start)
	for _, ip := range items[start:end] {
		out = append(out, ip.IP)
	}
	writeJSON(w, http.StatusOK, map[string]any{"floating_ips": out, "meta": meta})
}

func (s *Server) getServerByID(w http.ResponseWriter, proj *Project, id int64) {
	for _, srv := range proj.Servers {
		if srv.ID != id {
			continue
		}
		priv := make([]schema.ServerPrivateNet, 0, len(srv.PrivateNets))
		for _, pn := range srv.PrivateNets {
			priv = append(priv, schema.ServerPrivateNet{Network: pn.NetworkID, IP: pn.IP})
		}
		writeJSON(w, http.StatusOK, schema.ServerGetResponse{
			Server: schema.Server{ID: srv.ID, Name: srv.Name, PrivateNet: priv},
		})
		return
	}
	writeError(w, http.StatusNotFound, "not_found", "server not found")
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

func serverIDFromPath(path string) (int64, bool) {
	const prefix = "/servers/"
	if !strings.HasPrefix(path, prefix) {
		return 0, false
	}
	id, err := strconv.ParseInt(strings.TrimPrefix(path, prefix), 10, 64)
	return id, err == nil
}
