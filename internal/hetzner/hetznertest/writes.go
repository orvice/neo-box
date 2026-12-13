package hetznertest

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/hetznercloud/hcloud-go/v2/hcloud/schema"
)

// Request is one request the fake received.
type Request struct {
	Method string
	Path   string
	Query  string
	Body   string
	Token  string
}

// ActionMode says how the fake's asynchronous actions behave.
type ActionMode struct {
	// Polls is how many polls of GET /actions an action stays running for
	// before it succeeds; 0 means it has succeeded when the write answers.
	Polls int
	// Never makes actions run forever (a wait times out).
	Never bool
	// FailMessage makes actions finish with this error.
	FailMessage string
}

type fakeAction struct {
	schema.Action
	pollsLeft int
	never     bool
}

// SetActionMode sets how actions created from now on behave.
func (s *Server) SetActionMode(m ActionMode) {
	s.reqMu.Lock()
	defer s.reqMu.Unlock()
	s.actionMode = m
}

// Requests returns every request received so far, oldest first.
func (s *Server) Requests() []Request {
	s.reqMu.Lock()
	defer s.reqMu.Unlock()
	return append([]Request(nil), s.requests...)
}

// WriteRequests returns the non-GET requests received so far.
func (s *Server) WriteRequests() []Request {
	var out []Request
	for _, r := range s.Requests() {
		if r.Method != http.MethodGet {
			out = append(out, r)
		}
	}
	return out
}

// CountRequests counts requests with the method whose path equals path.
func (s *Server) CountRequests(method, path string) int {
	n := 0
	for _, r := range s.Requests() {
		if r.Method == method && r.Path == path {
			n++
		}
	}
	return n
}

// WithProject runs fn on the token's project while no request is handled, to
// read or change fixture state.
func (s *Server) WithProject(token string, fn func(*Project)) {
	s.mu.Lock()
	p := s.projects[token]
	s.mu.Unlock()
	s.reqMu.Lock()
	defer s.reqMu.Unlock()
	fn(p)
}

// recordAndGuard records the request and rejects writes of a Read-only token.
// It reports whether the response has been written.
func (s *Server) recordAndGuard(w http.ResponseWriter, r *http.Request, proj *Project, token string) bool {
	var body string
	if r.Body != nil && r.Method != http.MethodGet {
		b, _ := io.ReadAll(r.Body)
		_ = r.Body.Close()
		r.Body = io.NopCloser(bytes.NewReader(b))
		body = string(b)
	}
	s.requests = append(s.requests, Request{
		Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Body: body, Token: token,
	})
	if proj.ReadOnly && r.Method != http.MethodGet {
		writeError(w, http.StatusForbidden, "forbidden", "insufficient permissions")
		return true
	}
	return false
}

func (s *Server) allocID(start int64) int64 {
	if s.nextID < start {
		s.nextID = start
	}
	s.nextID++
	return s.nextID
}

func (s *Server) tick() time.Time {
	s.clock++
	return time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(s.clock) * time.Minute)
}

// newAction creates an action in the mode set with SetActionMode.
func (s *Server) newAction(command string, resources ...schema.ActionResourceReference) schema.Action {
	if s.actions == nil {
		s.actions = make(map[int64]*fakeAction)
	}
	s.nextActionID++
	now := time.Now().UTC()
	a := &fakeAction{Action: schema.Action{
		ID: s.nextActionID, Command: command, Started: now, Resources: resources,
	}}
	switch m := s.actionMode; {
	case m.FailMessage != "":
		a.Status, a.Progress = "error", 100
		a.Finished = &now
		a.Error = &schema.ActionError{Code: "action_failed", Message: m.FailMessage}
	case m.Never:
		a.Status, a.never = "running", true
	case m.Polls > 0:
		a.Status, a.pollsLeft = "running", m.Polls
	default:
		a.Status, a.Progress = "success", 100
		a.Finished = &now
	}
	s.actions[a.ID] = a
	return a.Action
}

// ActionsCreated is how many actions the fake has created.
func (s *Server) ActionsCreated() int {
	s.reqMu.Lock()
	defer s.reqMu.Unlock()
	return int(s.nextActionID)
}

func (s *Server) listActions(w http.ResponseWriter, r *http.Request) {
	var out []schema.Action
	ids := r.URL.Query()["id"]
	for _, raw := range ids {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			continue
		}
		a, ok := s.actions[id]
		if !ok {
			continue
		}
		if a.Status == "running" && !a.never {
			a.pollsLeft--
			if a.pollsLeft <= 0 {
				now := time.Now().UTC()
				a.Status, a.Progress, a.Finished = "success", 100, &now
			}
		}
		out = append(out, a.Action)
	}
	listPaged(w, r, out, "actions")
}

func actionsBody(actions ...schema.Action) map[string]any {
	return map[string]any{"actions": actions}
}

// serveWriteSupportGet serves the GETs that only exist for writes (actions,
// single resources). It reports whether the request was handled.
func (s *Server) serveWriteSupportGet(w http.ResponseWriter, r *http.Request, proj *Project) bool {
	path := r.URL.Path
	switch {
	case path == "/actions":
		s.listActions(w, r)
		return true
	case strings.HasPrefix(path, "/actions/"):
		id, _ := strconv.ParseInt(strings.TrimPrefix(path, "/actions/"), 10, 64)
		a, ok := s.actions[id]
		if !ok {
			writeError(w, http.StatusNotFound, "not_found", "action not found")
			return true
		}
		writeJSON(w, http.StatusOK, map[string]any{"action": a.Action})
		return true
	case strings.HasPrefix(path, "/ssh_keys/"):
		id := idFromPath(path, "/ssh_keys/")
		for _, k := range proj.SSHKeys {
			if k.ID == id {
				writeJSON(w, http.StatusOK, map[string]any{"ssh_key": schema.SSHKey{
					ID: k.ID, Name: k.Name, Fingerprint: k.Fingerprint, PublicKey: k.PublicKey,
					Labels: k.Labels, Created: time.Now().UTC(),
				}})
				return true
			}
		}
		writeError(w, http.StatusNotFound, "not_found", "SSH key not found")
		return true
	case strings.HasPrefix(path, "/firewalls/"):
		fw := findFirewall(proj, idFromPath(path, "/firewalls/"))
		if fw == nil {
			writeError(w, http.StatusNotFound, "not_found", "firewall not found")
			return true
		}
		writeJSON(w, http.StatusOK, map[string]any{"firewall": firewallToSchema(fw)})
		return true
	case strings.HasPrefix(path, "/volumes/"):
		v := findVolume(proj, idFromPath(path, "/volumes/"))
		if v == nil {
			writeError(w, http.StatusNotFound, "not_found", "volume not found")
			return true
		}
		writeJSON(w, http.StatusOK, map[string]any{"volume": volumeToSchema(v)})
		return true
	case strings.HasPrefix(path, "/images/"):
		img := findImage(proj, idFromPath(path, "/images/"))
		if img == nil {
			writeError(w, http.StatusNotFound, "not_found", "image not found")
			return true
		}
		writeJSON(w, http.StatusOK, map[string]any{"image": imageToSchema(*img)})
		return true
	}
	return false
}

func idFromPath(path, prefix string) int64 {
	rest := strings.TrimPrefix(path, prefix)
	if i := strings.Index(rest, "/"); i >= 0 {
		rest = rest[:i]
	}
	id, _ := strconv.ParseInt(rest, 10, 64)
	return id
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "json_error", "invalid JSON")
		return false
	}
	return true
}

// serveMutation handles every non-GET request. It reports whether the path
// was a known one.
func (s *Server) serveMutation(w http.ResponseWriter, r *http.Request, proj *Project) bool {
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	switch {
	case len(parts) >= 2 && parts[0] == "servers":
		return s.mutateServer(w, r, proj, parts)
	case len(parts) >= 2 && parts[0] == "firewalls":
		return s.mutateFirewall(w, r, proj, parts)
	case len(parts) >= 2 && parts[0] == "volumes":
		return s.mutateVolume(w, r, proj, parts)
	case len(parts) == 2 && parts[0] == "images" && r.Method == http.MethodDelete:
		return s.deleteImage(w, proj, idFromPath(r.URL.Path, "/images/"))
	case len(parts) == 1 && parts[0] == "ssh_keys" && r.Method == http.MethodPost:
		return s.createSSHKey(w, r, proj)
	case len(parts) == 2 && parts[0] == "ssh_keys" && r.Method == http.MethodDelete:
		return s.deleteSSHKey(w, proj, idFromPath(r.URL.Path, "/ssh_keys/"))
	}
	return false
}

func findServer(proj *Project, id int64) *ComputeServer {
	for i := range proj.ComputeServers {
		if proj.ComputeServers[i].ID == id {
			return &proj.ComputeServers[i]
		}
	}
	return nil
}

func findFirewall(proj *Project, id int64) *FirewallFixture {
	for i := range proj.Firewalls {
		if proj.Firewalls[i].ID == id {
			return &proj.Firewalls[i]
		}
	}
	return nil
}

func findVolume(proj *Project, id int64) *VolumeFixture {
	for i := range proj.Volumes {
		if proj.Volumes[i].ID == id {
			return &proj.Volumes[i]
		}
	}
	return nil
}

func findImage(proj *Project, id int64) *ImageFixture {
	for i := range proj.Images {
		if proj.Images[i].ID == id {
			return &proj.Images[i]
		}
	}
	return nil
}

func serverRef(id int64) schema.ActionResourceReference {
	return schema.ActionResourceReference{ID: id, Type: "server"}
}

func (s *Server) mutateServer(w http.ResponseWriter, r *http.Request, proj *Project, parts []string) bool {
	id, _ := strconv.ParseInt(parts[1], 10, 64)
	srv := findServer(proj, id)
	if srv == nil {
		writeError(w, http.StatusNotFound, "not_found", "server not found")
		return true
	}
	if len(parts) == 2 && r.Method == http.MethodPut {
		var req struct {
			Name   *string            `json:"name"`
			Labels *map[string]string `json:"labels"`
		}
		if !decode(w, r, &req) {
			return true
		}
		if req.Name != nil {
			srv.Name = *req.Name
		}
		if req.Labels != nil {
			srv.Labels = *req.Labels
		}
		writeJSON(w, http.StatusOK, map[string]any{"server": computeToServerAPI(srv)})
		return true
	}
	if len(parts) != 4 || parts[2] != "actions" || r.Method != http.MethodPost {
		return false
	}
	name := parts[3]
	switch name {
	case "poweron", "reboot", "reset", "shutdown", "poweroff":
		a := s.newAction(name, serverRef(id))
		if s.actionApplies(a) {
			if name == "shutdown" || name == "poweroff" {
				srv.Status = "off"
			} else {
				srv.Status = "running"
			}
		}
		writeJSON(w, http.StatusCreated, map[string]any{"action": a})
	case "enable_backup":
		var req struct {
			BackupWindow string `json:"backup_window"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		a := s.newAction(name, serverRef(id))
		if s.actionApplies(a) {
			srv.BackupWindow = req.BackupWindow
			if srv.BackupWindow == "" {
				srv.BackupWindow = "22-02"
			}
		}
		writeJSON(w, http.StatusCreated, map[string]any{"action": a})
	case "disable_backup":
		a := s.newAction(name, serverRef(id))
		if s.actionApplies(a) {
			srv.BackupWindow = ""
		}
		writeJSON(w, http.StatusCreated, map[string]any{"action": a})
	case "change_protection":
		var req struct {
			Delete  *bool `json:"delete"`
			Rebuild *bool `json:"rebuild"`
		}
		if !decode(w, r, &req) {
			return true
		}
		a := s.newAction(name, serverRef(id))
		if s.actionApplies(a) {
			if req.Delete != nil {
				srv.ProtectionDelete = *req.Delete
			}
			if req.Rebuild != nil {
				srv.ProtectionRebuild = *req.Rebuild
			}
		}
		writeJSON(w, http.StatusCreated, map[string]any{"action": a})
	case "create_image":
		var req struct {
			Type        string            `json:"type"`
			Description string            `json:"description"`
			Labels      map[string]string `json:"labels"`
		}
		if !decode(w, r, &req) {
			return true
		}
		if req.Type == "" {
			req.Type = "snapshot"
		}
		img := ImageFixture{
			ID: s.allocID(9000), Type: req.Type, Description: req.Description,
			ImageSize: 1.5, DiskSize: float32(srv.DiskGB), Created: s.tick(), Status: "available",
			Labels:      req.Labels,
			CreatedFrom: &schema.ImageCreatedFrom{ID: srv.ID, Name: srv.Name},
		}
		a := s.newAction(name, serverRef(id), schema.ActionResourceReference{ID: img.ID, Type: "image"})
		if a.Status == "error" {
			writeJSON(w, http.StatusCreated, map[string]any{"action": a, "image": imageToSchema(img)})
			return true
		}
		if a.Status == "running" {
			img.Status = "creating"
		}
		proj.Images = append(proj.Images, img)
		writeJSON(w, http.StatusCreated, map[string]any{"action": a, "image": imageToSchema(img)})
	default:
		return false
	}
	return true
}

// actionApplies reports whether an action's effect should be applied to the
// fixture state: not for failed and never-finishing ones.
func (s *Server) actionApplies(a schema.Action) bool {
	if a.Status == "error" {
		return false
	}
	if act := s.actions[a.ID]; act != nil && act.never {
		return false
	}
	return true
}

func firewallToSchema(fw *FirewallFixture) schema.Firewall {
	return schema.Firewall{
		ID: fw.ID, Name: fw.Name, Labels: fw.Labels, Rules: fw.Rules,
		AppliedTo: fw.AppliedTo, Created: time.Now().UTC(),
	}
}

func (s *Server) mutateFirewall(w http.ResponseWriter, r *http.Request, proj *Project, parts []string) bool {
	if len(parts) != 4 || parts[2] != "actions" || r.Method != http.MethodPost {
		return false
	}
	id, _ := strconv.ParseInt(parts[1], 10, 64)
	fw := findFirewall(proj, id)
	if fw == nil {
		writeError(w, http.StatusNotFound, "not_found", "firewall not found")
		return true
	}
	fwRef := schema.ActionResourceReference{ID: id, Type: "firewall"}
	switch parts[3] {
	case "set_rules":
		var req schema.FirewallActionSetRulesRequest
		if !decode(w, r, &req) {
			return true
		}
		a := s.newAction("set_firewall_rules", fwRef)
		if s.actionApplies(a) {
			rules := make([]schema.FirewallRule, 0, len(req.Rules))
			for _, rr := range req.Rules {
				rules = append(rules, schema.FirewallRule{
					Direction: rr.Direction, SourceIPs: rr.SourceIPs, DestinationIPs: rr.DestinationIPs,
					Protocol: rr.Protocol, Port: rr.Port, Description: rr.Description,
				})
			}
			fw.Rules = rules
		}
		writeJSON(w, http.StatusCreated, actionsBody(a))
	case "apply_to_resources":
		var req schema.FirewallActionApplyToResourcesRequest
		if !decode(w, r, &req) {
			return true
		}
		a := s.newAction("apply_firewall", fwRef)
		if s.actionApplies(a) {
			for _, res := range req.ApplyTo {
				applyFirewallResource(proj, fw, res)
			}
		}
		writeJSON(w, http.StatusCreated, actionsBody(a))
	case "remove_from_resources":
		var req schema.FirewallActionRemoveFromResourcesRequest
		if !decode(w, r, &req) {
			return true
		}
		a := s.newAction("remove_firewall", fwRef)
		if s.actionApplies(a) {
			for _, res := range req.RemoveFrom {
				removeFirewallResource(proj, fw, res)
			}
		}
		writeJSON(w, http.StatusCreated, actionsBody(a))
	default:
		return false
	}
	return true
}

func sameResource(a, b schema.FirewallResource) bool {
	if a.Type != b.Type {
		return false
	}
	switch a.Type {
	case "server":
		return a.Server != nil && b.Server != nil && a.Server.ID == b.Server.ID
	case "label_selector":
		return a.LabelSelector != nil && b.LabelSelector != nil && a.LabelSelector.Selector == b.LabelSelector.Selector
	}
	return false
}

func applyFirewallResource(proj *Project, fw *FirewallFixture, res schema.FirewallResource) {
	for _, cur := range fw.AppliedTo {
		if sameResource(cur, res) {
			return
		}
	}
	fw.AppliedTo = append(fw.AppliedTo, schema.FirewallResource{
		Type: res.Type, Server: res.Server, LabelSelector: res.LabelSelector,
	})
	if res.Type == "server" && res.Server != nil {
		if srv := findServer(proj, res.Server.ID); srv != nil {
			srv.FirewallIDs = append(srv.FirewallIDs, fw.ID)
		}
	}
}

func removeFirewallResource(proj *Project, fw *FirewallFixture, res schema.FirewallResource) {
	kept := fw.AppliedTo[:0:0]
	for _, cur := range fw.AppliedTo {
		if !sameResource(cur, res) {
			kept = append(kept, cur)
		}
	}
	fw.AppliedTo = kept
	if res.Type == "server" && res.Server != nil {
		if srv := findServer(proj, res.Server.ID); srv != nil {
			ids := srv.FirewallIDs[:0:0]
			for _, id := range srv.FirewallIDs {
				if id != fw.ID {
					ids = append(ids, id)
				}
			}
			srv.FirewallIDs = ids
		}
	}
}

func volumeToSchema(v *VolumeFixture) schema.Volume {
	return schema.Volume{
		ID: v.ID, Name: v.Name, Status: v.Status, Server: v.ServerID,
		Location: DefaultLocation(v.Location), Size: v.Size, Format: v.Format,
		Labels: v.Labels, LinuxDevice: v.LinuxDevice, Created: time.Now().UTC(),
	}
}

func (s *Server) mutateVolume(w http.ResponseWriter, r *http.Request, proj *Project, parts []string) bool {
	if len(parts) != 4 || parts[2] != "actions" || r.Method != http.MethodPost {
		return false
	}
	id, _ := strconv.ParseInt(parts[1], 10, 64)
	vol := findVolume(proj, id)
	if vol == nil {
		writeError(w, http.StatusNotFound, "not_found", "volume not found")
		return true
	}
	ref := schema.ActionResourceReference{ID: id, Type: "volume"}
	switch parts[3] {
	case "attach":
		var req schema.VolumeActionAttachVolumeRequest
		if !decode(w, r, &req) {
			return true
		}
		srv := findServer(proj, req.Server)
		if srv == nil {
			writeError(w, http.StatusUnprocessableEntity, "invalid_input", "server not found")
			return true
		}
		if vol.ServerID != nil {
			writeError(w, http.StatusConflict, "volume_already_attached", "volume is already attached to a server, detach first")
			return true
		}
		a := s.newAction("attach_volume", ref, serverRef(srv.ID))
		if s.actionApplies(a) {
			sid := srv.ID
			vol.ServerID = &sid
			srv.VolumeIDs = append(srv.VolumeIDs, vol.ID)
		}
		writeJSON(w, http.StatusCreated, map[string]any{"action": a})
	case "detach":
		a := s.newAction("detach_volume", ref)
		if s.actionApplies(a) && vol.ServerID != nil {
			if srv := findServer(proj, *vol.ServerID); srv != nil {
				ids := srv.VolumeIDs[:0:0]
				for _, v := range srv.VolumeIDs {
					if v != vol.ID {
						ids = append(ids, v)
					}
				}
				srv.VolumeIDs = ids
			}
			vol.ServerID = nil
		}
		writeJSON(w, http.StatusCreated, map[string]any{"action": a})
	case "resize":
		var req schema.VolumeActionResizeVolumeRequest
		if !decode(w, r, &req) {
			return true
		}
		if req.Size <= vol.Size {
			writeError(w, http.StatusUnprocessableEntity, "invalid_input", "size must be greater than the current size")
			return true
		}
		a := s.newAction("resize_volume", ref)
		if s.actionApplies(a) {
			vol.Size = req.Size
		}
		writeJSON(w, http.StatusCreated, map[string]any{"action": a})
	default:
		return false
	}
	return true
}

func (s *Server) deleteImage(w http.ResponseWriter, proj *Project, id int64) bool {
	for i := range proj.Images {
		if proj.Images[i].ID != id {
			continue
		}
		if proj.Images[i].ProtectedDelete {
			writeError(w, http.StatusConflict, "protected", "image is delete protected")
			return true
		}
		proj.Images = append(proj.Images[:i], proj.Images[i+1:]...)
		w.WriteHeader(http.StatusNoContent)
		return true
	}
	writeError(w, http.StatusNotFound, "not_found", "image not found")
	return true
}

func (s *Server) createSSHKey(w http.ResponseWriter, r *http.Request, proj *Project) bool {
	var req schema.SSHKeyCreateRequest
	if !decode(w, r, &req) {
		return true
	}
	if req.Name == "" || !strings.HasPrefix(req.PublicKey, "ssh-") && !strings.HasPrefix(req.PublicKey, "ecdsa-") {
		writeError(w, http.StatusUnprocessableEntity, "invalid_input", "invalid input in fields 'name', 'public_key'")
		return true
	}
	for _, k := range proj.SSHKeys {
		if k.Name == req.Name || k.PublicKey == req.PublicKey {
			writeError(w, http.StatusConflict, "uniqueness_error", "SSH key with the same name or public key already exists")
			return true
		}
	}
	key := SSHKey{
		ID: s.allocID(7000), Name: req.Name, PublicKey: req.PublicKey,
		Fingerprint: "fp:" + strconv.FormatInt(s.nextID, 10),
	}
	if req.Labels != nil {
		key.Labels = *req.Labels
	}
	proj.SSHKeys = append(proj.SSHKeys, key)
	writeJSON(w, http.StatusCreated, map[string]any{"ssh_key": schema.SSHKey{
		ID: key.ID, Name: key.Name, Fingerprint: key.Fingerprint, PublicKey: key.PublicKey,
		Labels: key.Labels, Created: time.Now().UTC(),
	}})
	return true
}

func (s *Server) deleteSSHKey(w http.ResponseWriter, proj *Project, id int64) bool {
	for i := range proj.SSHKeys {
		if proj.SSHKeys[i].ID == id {
			proj.SSHKeys = append(proj.SSHKeys[:i], proj.SSHKeys[i+1:]...)
			w.WriteHeader(http.StatusNoContent)
			return true
		}
	}
	writeError(w, http.StatusNotFound, "not_found", "SSH key not found")
	return true
}

// labelsMatch implements the subset of Hetzner label selectors Neo Box uses:
// comma separated "key", "key=value", "key==value", "key!=value".
func labelsMatch(labels map[string]string, selector string) bool {
	selector = strings.TrimSpace(selector)
	if selector == "" {
		return true
	}
	for _, term := range strings.Split(selector, ",") {
		term = strings.TrimSpace(term)
		switch {
		case strings.Contains(term, "!="):
			kv := strings.SplitN(term, "!=", 2)
			if v, ok := labels[kv[0]]; ok && v == kv[1] {
				return false
			}
		case strings.Contains(term, "="):
			kv := strings.SplitN(strings.Replace(term, "==", "=", 1), "=", 2)
			if v, ok := labels[kv[0]]; !ok || v != kv[1] {
				return false
			}
		case term != "":
			if _, ok := labels[term]; !ok {
				return false
			}
		}
	}
	return true
}
