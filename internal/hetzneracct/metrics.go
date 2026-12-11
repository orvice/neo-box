package hetzneracct

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/hetznercloud/hcloud-go/v2/hcloud"
	"google.golang.org/protobuf/types/known/timestamppb"

	neoboxv1 "go.orx.me/apps/neo-box/pkg/proto/neobox/v1"
)

// MetricsWindowRange maps a UI metrics window to Hetzner GetMetrics start, end, and step (seconds).
func MetricsWindowRange(window neoboxv1.HetznerMetricsWindow, now time.Time) (start, end time.Time, step int, err error) {
	now = now.UTC()
	end = now
	switch window {
	case neoboxv1.HetznerMetricsWindow_HETZNER_METRICS_WINDOW_ONE_HOUR:
		start = end.Add(-time.Hour)
		step = 60
	case neoboxv1.HetznerMetricsWindow_HETZNER_METRICS_WINDOW_TWENTY_FOUR_HOURS:
		start = end.Add(-24 * time.Hour)
		step = 300
	case neoboxv1.HetznerMetricsWindow_HETZNER_METRICS_WINDOW_SEVEN_DAYS:
		start = end.Add(-7 * 24 * time.Hour)
		step = 3600
	case neoboxv1.HetznerMetricsWindow_HETZNER_METRICS_WINDOW_THIRTY_DAYS:
		start = end.Add(-30 * 24 * time.Hour)
		step = 7200
	default:
		return time.Time{}, time.Time{}, 0, fmt.Errorf("unsupported metrics window %v", window)
	}
	return start, end, step, nil
}

// ServerMetricsBundle holds normalized metrics series for one server.
type ServerMetricsBundle struct {
	CPU     []MetricsSeries
	Disk    []MetricsSeries
	Network []MetricsSeries
}

// MetricsSeries is one named time series.
type MetricsSeries struct {
	Name   string
	Points []MetricsPoint
}

// MetricsPoint is one sample.
type MetricsPoint struct {
	Time  time.Time
	Value float64
}

// NormalizeServerMetrics converts hcloud metrics into UI series grouped by category.
func NormalizeServerMetrics(m *hcloud.ServerMetrics) ServerMetricsBundle {
	if m == nil {
		return ServerMetricsBundle{}
	}
	keys := make([]string, 0, len(m.TimeSeries))
	for key := range m.TimeSeries {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	var out ServerMetricsBundle
	for _, key := range keys {
		vals := m.TimeSeries[key]
		series := MetricsSeries{Name: normalizeMetricName(key), Points: metricValues(vals)}
		switch metricCategory(key) {
		case "cpu":
			out.CPU = append(out.CPU, series)
		case "disk":
			out.Disk = append(out.Disk, series)
		case "network":
			out.Network = append(out.Network, series)
		}
	}
	sortMetricsSeries(out.CPU)
	sortMetricsSeries(out.Disk)
	sortMetricsSeries(out.Network)
	return out
}

func sortMetricsSeries(series []MetricsSeries) {
	sort.Slice(series, func(i, j int) bool { return series[i].Name < series[j].Name })
}

func metricCategory(key string) string {
	switch {
	case key == "cpu" || strings.HasPrefix(key, "cpu."):
		return "cpu"
	case strings.HasPrefix(key, "disk"):
		return "disk"
	case strings.HasPrefix(key, "network"):
		return "network"
	default:
		return ""
	}
}

var metricNameAliases = map[string]string{
	"cpu":                     "cpu",
	"disk.0.iops.read":        "disk_read",
	"disk.0.iops.write":       "disk_write",
	"disk.0.bandwidth.read":   "disk_read_bandwidth",
	"disk.0.bandwidth.write":  "disk_write_bandwidth",
	"network.0.bandwidth.in":  "network_in",
	"network.0.bandwidth.out": "network_out",
	"network.0.pps.in":        "network_pps_in",
	"network.0.pps.out":       "network_pps_out",
}

func normalizeMetricName(key string) string {
	if n, ok := metricNameAliases[key]; ok {
		return n
	}
	return strings.ReplaceAll(key, ".", "_")
}

func metricValues(vals []hcloud.ServerMetricsValue) []MetricsPoint {
	out := make([]MetricsPoint, 0, len(vals))
	for _, v := range vals {
		f, err := strconv.ParseFloat(strings.TrimSpace(v.Value), 64)
		if err != nil {
			continue
		}
		sec := int64(v.Timestamp)
		nsec := int64((v.Timestamp - float64(sec)) * 1e9)
		out = append(out, MetricsPoint{
			Time:  time.Unix(sec, nsec).UTC(),
			Value: f,
		})
	}
	return out
}

// MetricsSeriesToProto maps domain metrics to protobuf.
func MetricsSeriesToProto(s []MetricsSeries) []*neoboxv1.HetznerMetricsSeries {
	if len(s) == 0 {
		return nil
	}
	out := make([]*neoboxv1.HetznerMetricsSeries, 0, len(s))
	for i := range s {
		points := make([]*neoboxv1.HetznerMetricsPoint, 0, len(s[i].Points))
		for _, pt := range s[i].Points {
			points = append(points, &neoboxv1.HetznerMetricsPoint{
				Timestamp: timestamppb.New(pt.Time),
				Value:     pt.Value,
			})
		}
		out = append(out, &neoboxv1.HetznerMetricsSeries{Name: s[i].Name, Points: points})
	}
	return out
}
