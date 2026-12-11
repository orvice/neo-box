package hetznertest

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/hetznercloud/hcloud-go/v2/hcloud/schema"
)

// ComputeServer is one fake cloud server in a project.
type ComputeServer struct {
	ID                int64
	Name              string
	Status            string
	Created           time.Time
	IPv4              string
	IPv6              string
	PrivateIPs        []string
	PrivateNetworks   []int64
	FirewallIDs       []int64
	VolumeIDs         []int64
	Location          string
	Datacenter        string
	ServerTypeName    string
	ServerTypeDesc    string
	Cores             int
	MemoryGB          float32
	DiskGB            int
	OutgoingTraffic   uint64
	IngoingTraffic    uint64
	IncludedTraffic   uint64
	BackupWindow      string
	Labels            map[string]string
	ProtectionDelete  bool
	ProtectionRebuild bool
	ImageID           int64
	ImageName         string
	ImageDesc         string
	OSFlavor          string
	OSVersion         string
}

// ListServers returns fixture servers matching list pagination.
func (s *Server) listServers(w http.ResponseWriter, r *http.Request, proj *Project) {
	page, perPage := pageParams(r)
	if len(proj.ComputeServers) == 0 && proj.Overview != nil {
		s.listOverviewServers(w, page, perPage, proj.Overview.Servers)
		return
	}
	servers := proj.ComputeServers
	start := (page - 1) * perPage
	if start > len(servers) {
		start = len(servers)
	}
	end := start + perPage
	if end > len(servers) {
		end = len(servers)
	}
	slice := servers[start:end]
	out := make([]serverAPI, 0, len(slice))
	for i := range slice {
		out = append(out, computeToServerAPI(&slice[i]))
	}
	next := 0
	last := 1
	if len(servers) > 0 {
		last = (len(servers) + perPage - 1) / perPage
	}
	if end < len(servers) {
		next = page + 1
	}
	meta := map[string]any{
		"pagination": map[string]any{
			"page":          page,
			"per_page":      perPage,
			"previous_page": max(1, page-1),
			"next_page":     next,
			"last_page":     last,
			"total_entries": len(servers),
		},
	}
	writeJSON(w, http.StatusOK, map[string]any{"servers": out, "meta": meta})
}

func (s *Server) serveServerSubresource(w http.ResponseWriter, r *http.Request, path string, proj *Project) {
	rest := strings.TrimPrefix(path, "/servers/")
	parts := strings.SplitN(rest, "/", 2)
	idStr := parts[0]
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusNotFound, "not_found", "server not found")
		return
	}
	var found *ComputeServer
	for i := range proj.ComputeServers {
		if proj.ComputeServers[i].ID == id {
			found = &proj.ComputeServers[i]
			break
		}
	}
	if found == nil {
		for i := range proj.ServerRefs {
			ref := &proj.ServerRefs[i]
			if ref.ID != id {
				continue
			}
			if len(parts) == 1 {
				if r.Method != http.MethodGet {
					writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
					return
				}
				priv := make([]schema.ServerPrivateNet, 0, len(ref.PrivateNets))
				for _, pn := range ref.PrivateNets {
					priv = append(priv, schema.ServerPrivateNet{Network: pn.NetworkID, IP: pn.IP})
				}
				writeJSON(w, http.StatusOK, map[string]any{
					"server": schema.Server{ID: ref.ID, Name: ref.Name, PrivateNet: priv},
				})
				return
			}
			writeError(w, http.StatusNotFound, "not_found", "resource not found")
			return
		}
		writeError(w, http.StatusNotFound, "not_found", "server not found")
		return
	}
	if len(parts) == 1 {
		if r.Method != http.MethodGet {
			writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"server": computeToServerAPI(found)})
		return
	}
	if parts[1] == "metrics" && r.Method == http.MethodGet {
		s.serveServerMetrics(w, r, id, found)
		return
	}
	writeError(w, http.StatusNotFound, "not_found", "resource not found")
}

func computeToSchema(srv *ComputeServer) schema.Server {
	if srv == nil {
		return schema.Server{}
	}
	created := srv.Created
	if created.IsZero() {
		created = time.Date(2024, 1, 15, 10, 0, 0, 0, time.UTC)
	}
	out := schema.Server{
		ID:      srv.ID,
		Name:    srv.Name,
		Status:  srv.Status,
		Created: created,
		PublicNet: schema.ServerPublicNet{
			IPv4: schema.ServerPublicNetIPv4{IP: srv.IPv4},
			IPv6: schema.ServerPublicNetIPv6{IP: srv.IPv6},
		},
		ServerType: schema.ServerType{
			Name:        srv.ServerTypeName,
			Description: srv.ServerTypeDesc,
			Cores:       srv.Cores,
			Memory:      srv.MemoryGB,
			Disk:        srv.DiskGB,
		},
		Location: schema.Location{Name: srv.Location},
		Labels:   srv.Labels,
		Protection: schema.ServerProtection{
			Delete:  srv.ProtectionDelete,
			Rebuild: srv.ProtectionRebuild,
		},
		IncludedTraffic: srv.IncludedTraffic,
		Volumes:         append([]int64(nil), srv.VolumeIDs...),
	}
	if srv.OutgoingTraffic > 0 {
		v := srv.OutgoingTraffic
		out.OutgoingTraffic = &v
	}
	if srv.IngoingTraffic > 0 {
		v := srv.IngoingTraffic
		out.IngoingTraffic = &v
	}
	if srv.BackupWindow != "" {
		out.BackupWindow = &srv.BackupWindow
	}
	for _, fw := range srv.FirewallIDs {
		out.PublicNet.Firewalls = append(out.PublicNet.Firewalls, schema.ServerFirewall{ID: fw, Status: "applied"})
	}
	for i, ip := range srv.PrivateIPs {
		netID := int64(0)
		if i < len(srv.PrivateNetworks) {
			netID = srv.PrivateNetworks[i]
		}
		out.PrivateNet = append(out.PrivateNet, schema.ServerPrivateNet{
			Network: netID,
			IP:      ip,
		})
	}
	if srv.ImageID != 0 || srv.ImageName != "" {
		img := &schema.Image{
			ID:          srv.ImageID,
			Description: srv.ImageDesc,
			OSFlavor:    srv.OSFlavor,
		}
		if srv.ImageName != "" {
			name := srv.ImageName
			img.Name = &name
		}
		if srv.OSVersion != "" {
			ver := srv.OSVersion
			img.OSVersion = &ver
		}
		out.Image = img
	}
	return out
}

type serverAPI struct {
	schema.Server
	Datacenter *schema.Datacenter `json:"datacenter,omitempty"`
}

func computeToServerAPI(srv *ComputeServer) serverAPI {
	body := serverAPI{Server: computeToSchema(srv)}
	if srv != nil && srv.Datacenter != "" {
		body.Datacenter = &schema.Datacenter{Name: srv.Datacenter, Description: srv.Datacenter}
	}
	return body
}

// DemoComputeServer returns a rich server used in tests.
func DemoComputeServer() ComputeServer {
	return ComputeServer{
		ID:               101,
		Name:             "web-01",
		Status:           "running",
		Created:          time.Date(2024, 3, 10, 8, 30, 0, 0, time.UTC),
		IPv4:             "203.0.113.10",
		IPv6:             "2001:db8::10/64",
		PrivateIPs:       []string{"10.0.0.3"},
		PrivateNetworks:  []int64{9001},
		FirewallIDs:      []int64{7001},
		VolumeIDs:        []int64{5001},
		Location:         "fsn1",
		Datacenter:       "fsn1-dc14",
		ServerTypeName:   "cx22",
		ServerTypeDesc:   "CX22",
		Cores:            2,
		MemoryGB:         4,
		DiskGB:           40,
		OutgoingTraffic:  20_000_000_000,
		IngoingTraffic:   5_000_000_000,
		IncludedTraffic:  20_971_520_000,
		BackupWindow:     "22-02",
		Labels:           map[string]string{"env": "prod", "role": "web"},
		ProtectionDelete: true,
		ImageID:          14,
		ImageName:        "ubuntu-24.04",
		ImageDesc:        "Ubuntu 24.04",
		OSFlavor:         "ubuntu",
		OSVersion:        "24.04",
	}
}

// PaginatedServerSet builds n named servers for pagination tests.
func PaginatedServerSet(n int) []ComputeServer {
	out := make([]ComputeServer, 0, n)
	for i := 1; i <= n; i++ {
		out = append(out, ComputeServer{
			ID:             int64(1000 + i),
			Name:           "node-" + strconv.Itoa(i),
			Status:         "running",
			IPv4:           "203.0.113." + strconv.Itoa(i%200+10),
			Location:       "nbg1",
			Datacenter:     "nbg1-dc3",
			ServerTypeName: "cx11",
			Cores:          1,
			MemoryGB:       2,
			DiskGB:         20,
		})
	}
	return out
}

// listOverviewServers serves the raw schema servers of an OverviewData fixture.
func (s *Server) listOverviewServers(w http.ResponseWriter, page, perPage int, servers []schema.Server) {
	meta := paginateSlice(page, perPage, len(servers))
	start := (page - 1) * perPage
	if start > len(servers) {
		start = len(servers)
	}
	end := start + perPage
	if end > len(servers) {
		end = len(servers)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"servers": servers[start:end],
		"meta":    meta,
	})
}
