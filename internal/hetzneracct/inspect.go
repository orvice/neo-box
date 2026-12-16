package hetzneracct

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"butterfly.orx.me/core/log"
	"github.com/hetznercloud/hcloud-go/v2/hcloud"

	"go.orx.me/apps/neo-box/internal/hetzner"
	"go.orx.me/apps/neo-box/internal/notify"
	connrepo "go.orx.me/apps/neo-box/internal/repo/connection"
	hzrepo "go.orx.me/apps/neo-box/internal/repo/hetzner"
)

// The background inspection reads each Hetzner connection once an hour (7
// list calls and one pricing call, far below the 3,600 requests an hour
// Hetzner allows and behind the connection's rate limiter), stores the day's
// snapshot the first time it runs on a UTC day, and raises the alerts below
// when the connection has alerts on. Every alert key holds its period or the
// resource it is about, so notify delivers it once per period.
const (
	// Shares of a server's included monthly traffic that raise an alert.
	trafficWarnShare = 0.80
	trafficHighShare = 0.95
	// idleMinDays is how many days a paid resource must have been idle
	// before it is reported.
	idleMinDays = 3

	lbHealthy   = "healthy"
	lbUnhealthy = "unhealthy"

	// maxListedResources caps the names an alert body lists.
	maxListedResources = 10
)

// DefaultInspectSchedule runs the inspection hourly, at minute 17 UTC.
const DefaultInspectSchedule = "CRON_TZ=UTC 17 * * * *"

// inspectSources are the lists an inspection reads (the billable ones: the
// snapshot and the budget need pricing, the alerts need servers, load
// balancers, volumes and IPs).
func inspectSources(source string) bool { return isBillable(source) }

// InspectAll inspects every Hetzner connection whose health is not error (a
// connection with a rejected token is skipped until the user fixes it; a
// successful test or update clears the status). It returns once all are done.
func (m *Manager) InspectAll(ctx context.Context) {
	m.mu.Lock()
	if m.inspecting {
		m.mu.Unlock()
		return
	}
	m.inspecting = true
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.inspecting = false
		m.mu.Unlock()
	}()

	logger := log.FromContext(ctx)
	conns, err := m.conns.List(ctx, connrepo.Filter{Provider: hetzner.ProviderType})
	if err != nil {
		logger.Error("list hetzner connections failed", "err", err)
		return
	}
	for _, c := range conns {
		if ctx.Err() != nil {
			return
		}
		if c.Status == connrepo.StatusError {
			continue
		}
		if err := m.InspectConnection(ctx, c); err != nil && !IsCredentialsRejected(err) {
			logger.Warn("hetzner inspection failed", "connection_id", c.ID, "err", err)
		}
	}
}

// InspectConnection runs one inspection of the connection: today's snapshot
// when it has none yet, and the alerts when they are on. When neither is due
// it makes no request. A rejected token marks the connection error.
func (m *Manager) InspectConnection(ctx context.Context, c *connrepo.Connection) error {
	var cfg hetzner.ConnectionConfig
	if err := m.conns.Open(c, &cfg, nil); err != nil {
		return err
	}
	now := m.now()
	today := dayOf(now)
	_, err := m.repo.GetDailySnapshot(ctx, c.ID, today)
	needSnapshot := errors.Is(err, hzrepo.ErrNotFound)
	if err != nil && !needSnapshot {
		return err
	}
	alerts := cfg.AlertsOn()
	if !needSnapshot && !alerts {
		return nil
	}
	acct, err := m.Open(c)
	if err != nil {
		return err
	}
	st, err := acct.collect(ctx, inspectSources)
	if err != nil {
		return err
	}
	if needSnapshot {
		snap, err := st.dailySnapshot(connectionRef{ID: c.ID, UserID: c.UserID}, today, now)
		if err == nil {
			err = m.repo.UpsertDailySnapshot(ctx, snap)
		}
		if err != nil {
			m.logSnapshotSkipped(ctx, c.ID, err)
		}
	}
	if !alerts {
		return nil
	}
	return m.raiseAlerts(ctx, c, cfg, st, now)
}

// raiseAlerts evaluates the alert rules on what an inspection collected and
// stores the state the next run compares with.
func (m *Manager) raiseAlerts(ctx context.Context, c *connrepo.Connection, cfg hetzner.ConnectionConfig, st *overviewState, now time.Time) error {
	prev, err := m.repo.GetInspectionState(ctx, c.ID)
	known := err == nil
	if err != nil && !errors.Is(err, hzrepo.ErrNotFound) {
		return err
	}
	if !known {
		prev = &hzrepo.InspectionState{}
	}
	next := &hzrepo.InspectionState{
		ConnectionID: c.ID, UserID: c.UserID, InspectedAt: now,
		ServerStatuses: prev.ServerStatuses, LBHealth: prev.LBHealth, IdleSince: prev.IdleSince,
	}
	r := alertRaiser{m: m, conn: c, now: now}

	if !st.failed["servers"] {
		next.ServerStatuses = serverStatuses(st.servers)
		if known {
			r.serverDown(ctx, st.servers, prev.ServerStatuses)
		}
		r.traffic(ctx, st.servers)
	}
	if !st.failed["load_balancers"] {
		next.LBHealth = lbHealth(st.loadBalancers)
		if known {
			r.lbUnhealthy(ctx, st.loadBalancers, prev.LBHealth)
		}
	}
	if cfg.MonthlyBudgetEUR > 0 {
		r.budget(ctx, st.cost(), cfg.MonthlyBudgetEUR)
	}
	next.IdleSince = r.idle(ctx, st, prev.IdleSince)

	if err := m.repo.SaveInspectionState(ctx, next); err != nil {
		return fmt.Errorf("save inspection state: %w", err)
	}
	return nil
}

type alertRaiser struct {
	m    *Manager
	conn *connrepo.Connection
	now  time.Time
}

func (r alertRaiser) send(ctx context.Context, a notify.Alert) {
	a.UserID, a.Source, a.ConnectionID = r.conn.UserID, "hetzner", r.conn.ID
	a.Link = "/connections/" + r.conn.ID
	r.m.notify(ctx, a)
}

func (r alertRaiser) key(kind string, parts ...string) string {
	return strings.Join(append([]string{"hetzner", r.conn.ID, kind}, parts...), ":")
}

func (r alertRaiser) month() string { return r.now.UTC().Format("2006-01") }
func (r alertRaiser) hour() string  { return r.now.UTC().Format("2006010215") }

// traffic alerts once per server, month and threshold when its outgoing
// traffic reaches 80% and 95% of the included traffic. Only the highest
// threshold passed is raised, so a jump past both is one alert.
func (r alertRaiser) traffic(ctx context.Context, servers []*hcloud.Server) {
	for _, s := range servers {
		if s == nil || s.IncludedTraffic == 0 {
			continue
		}
		share := float64(s.OutgoingTraffic) / float64(s.IncludedTraffic)
		var (
			threshold int
			sev       notify.Severity
		)
		switch {
		case share >= trafficHighShare:
			threshold, sev = 95, notify.Critical
		case share >= trafficWarnShare:
			threshold, sev = 80, notify.Warning
		default:
			continue
		}
		r.send(ctx, notify.Alert{
			Kind: "traffic_" + strconv.Itoa(threshold), Severity: sev,
			Key: r.key("traffic", strconv.FormatInt(s.ID, 10), r.month(), strconv.Itoa(threshold)),
			Title: fmt.Sprintf("%s: Hetzner server %s used %d%% of its monthly traffic",
				r.conn.Name, s.Name, threshold),
			Body: fmt.Sprintf("%s of %s outgoing traffic used this month (%.0f%%). Traffic over the included "+
				"amount is billed.", formatBytes(int64(s.OutgoingTraffic)), formatBytes(int64(s.IncludedTraffic)), share*100),
		})
	}
}

func isDown(status string) bool {
	return status == string(hcloud.ServerStatusOff) || status == string(hcloud.ServerStatusUnknown)
}

// serverDown alerts for a server that was up (or on its way, in any status
// but off and unknown) at the last inspection and is now off or unknown. A
// server that was already down, or is new, does not alert, and the key holds
// the hour, so a server that flaps alerts at most once an hour.
func (r alertRaiser) serverDown(ctx context.Context, servers []*hcloud.Server, prev map[string]string) {
	for _, s := range servers {
		if s == nil {
			continue
		}
		id := strconv.FormatInt(s.ID, 10)
		before, ok := prev[id]
		if !ok || before == "" || isDown(before) || !isDown(string(s.Status)) {
			continue
		}
		r.send(ctx, notify.Alert{
			Kind: "server_down", Severity: notify.Critical,
			Key:   r.key("server_down", id, r.hour()),
			Title: fmt.Sprintf("%s: Hetzner server %s is %s", r.conn.Name, s.Name, s.Status),
			Body:  fmt.Sprintf("It was %s at the last check (about an hour ago) and is now %s.", before, s.Status),
		})
	}
}

// lbUnhealthy alerts for a load balancer that has an unhealthy target now and
// had none at the last inspection.
func (r alertRaiser) lbUnhealthy(ctx context.Context, lbs []*hcloud.LoadBalancer, prev map[string]string) {
	for _, lb := range lbs {
		if lb == nil {
			continue
		}
		id := strconv.FormatInt(lb.ID, 10)
		n := unhealthyTargets(lb)
		if n == 0 || prev[id] == lbUnhealthy {
			continue
		}
		r.send(ctx, notify.Alert{
			Kind: "lb_unhealthy", Severity: notify.Warning,
			Key:   r.key("lb_unhealthy", id, r.hour()),
			Title: fmt.Sprintf("%s: Hetzner load balancer %s has unhealthy targets", r.conn.Name, lb.Name),
			Body:  fmt.Sprintf("%d of its targets fail their health check.", n),
		})
	}
}

// budget alerts once a month when the estimated monthly cost is over the
// connection's budget.
func (r alertRaiser) budget(ctx context.Context, cost MonthlyCostEstimate, budget float64) {
	if !cost.Complete || cost.TotalEURNet <= budget {
		return
	}
	r.send(ctx, notify.Alert{
		Kind: "budget_exceeded", Severity: notify.Warning,
		Key:   r.key("budget_exceeded", r.month()),
		Title: fmt.Sprintf("%s: Hetzner is over its €%.2f monthly budget", r.conn.Name, budget),
		Body: fmt.Sprintf("The estimated monthly cost (EUR net, from current resources and prices) is €%.2f, "+
			"against a budget of €%.2f.", cost.TotalEURNet, budget),
	})
}

// idle tracks paid resources that are not in use (volumes not attached,
// IPv4 primary IPs and floating IPs not assigned), alerts once a week for
// those idle for at least idleMinDays, and returns the new first-seen map.
// A kind whose list could not be read keeps its previous entries.
func (r alertRaiser) idle(ctx context.Context, st *overviewState, prev map[string]string) map[string]string {
	today := dayOf(r.now)
	next := make(map[string]string)
	names := make(map[string]string)
	carry := func(kind string) {
		for k, v := range prev {
			if strings.HasPrefix(k, kind+":") {
				next[k] = v
			}
		}
	}
	note := func(kind string, id int64, name string) {
		k := kind + ":" + strconv.FormatInt(id, 10)
		if since, ok := prev[k]; ok {
			next[k] = since
		} else {
			next[k] = today
		}
		names[k] = fmt.Sprintf("%s %q", strings.ReplaceAll(kind, "_", " "), name)
	}
	if st.failed["volumes"] {
		carry("volume")
	}
	for _, v := range st.volumes {
		if v != nil && v.Server == nil {
			note("volume", v.ID, v.Name)
		}
	}
	if st.failed["primary_ips"] {
		carry("primary_ip")
	}
	for _, p := range st.primaryIPs {
		if p != nil && p.Type == hcloud.PrimaryIPTypeIPv4 && p.AssigneeID == 0 {
			note("primary_ip", p.ID, p.Name)
		}
	}
	if st.failed["floating_ips"] {
		carry("floating_ip")
	}
	for _, f := range st.floatingIPs {
		if f != nil && f.Server == nil {
			note("floating_ip", f.ID, f.Name)
		}
	}

	var long []string
	for k, since := range next {
		d, err := time.Parse(hzrepo.DayLayout, since)
		if err != nil {
			continue
		}
		name, listed := names[k]
		if !listed {
			continue // carried over from an unreadable list
		}
		if int(r.now.UTC().Sub(d).Hours()/24) >= idleMinDays {
			long = append(long, name+" (since "+since+")")
		}
	}
	if len(long) == 0 {
		return next
	}
	sort.Strings(long)
	total := len(long)
	if total > maxListedResources {
		long = append(long[:maxListedResources], fmt.Sprintf("and %d more", total-maxListedResources))
	}
	year, week := r.now.UTC().ISOWeek()
	r.send(ctx, notify.Alert{
		Kind: "idle_resources", Severity: notify.Info,
		Key:   r.key("idle_resources", fmt.Sprintf("%d-W%02d", year, week)),
		Title: fmt.Sprintf("%s: %d paid Hetzner resources have been idle for days", r.conn.Name, total),
		Body:  "Not attached or assigned, but still billed: " + strings.Join(long, ", ") + ".",
	})
	return next
}

func serverStatuses(servers []*hcloud.Server) map[string]string {
	out := make(map[string]string, len(servers))
	for _, s := range servers {
		if s != nil {
			out[strconv.FormatInt(s.ID, 10)] = string(s.Status)
		}
	}
	return out
}

func lbHealth(lbs []*hcloud.LoadBalancer) map[string]string {
	out := make(map[string]string, len(lbs))
	for _, lb := range lbs {
		if lb == nil {
			continue
		}
		h := lbHealthy
		if unhealthyTargets(lb) > 0 {
			h = lbUnhealthy
		}
		out[strconv.FormatInt(lb.ID, 10)] = h
	}
	return out
}

// unhealthyTargets counts the targets of a load balancer with a failing
// health check, label selector targets by their resolved servers.
func unhealthyTargets(lb *hcloud.LoadBalancer) int {
	n := 0
	for _, t := range lb.Targets {
		if len(t.Targets) > 0 {
			for _, child := range t.Targets {
				if targetUnhealthy(child) {
					n++
				}
			}
			continue
		}
		if targetUnhealthy(t) {
			n++
		}
	}
	return n
}

func targetUnhealthy(t hcloud.LoadBalancerTarget) bool {
	for _, h := range t.HealthStatus {
		if h.Status == hcloud.LoadBalancerTargetHealthStatusStatusUnhealthy {
			return true
		}
	}
	return false
}

// formatBytes formats a size in binary units, like the dashboard: "1.5 TB".
func formatBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	v, i := float64(n), 0
	for v >= unit && i < 5 {
		v /= unit
		i++
	}
	return fmt.Sprintf("%.1f %s", v, []string{"B", "KB", "MB", "GB", "TB", "PB"}[i])
}
