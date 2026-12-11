package hetzneracct

import (
	"testing"
	"time"

	"github.com/hetznercloud/hcloud-go/v2/hcloud"
)

func TestNormalizeServerMetrics_sortsSeriesByNameAndRenamesDiskBandwidth(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	ts := float64(now.Unix())
	m := &hcloud.ServerMetrics{
		TimeSeries: map[string][]hcloud.ServerMetricsValue{
			"network.0.bandwidth.out": {{Timestamp: ts, Value: "1"}},
			"disk.0.iops.read":        {{Timestamp: ts, Value: "2"}},
			"cpu":                     {{Timestamp: ts, Value: "3"}},
			"disk.0.bandwidth.read":   {{Timestamp: ts, Value: "4"}},
		},
	}
	bundle := NormalizeServerMetrics(m)
	if len(bundle.CPU) != 1 || bundle.CPU[0].Name != "cpu" {
		t.Fatalf("cpu series: %+v", bundle.CPU)
	}
	if len(bundle.Disk) != 2 {
		t.Fatalf("disk series count: %d", len(bundle.Disk))
	}
	if bundle.Disk[0].Name != "disk_read" || bundle.Disk[1].Name != "disk_read_bandwidth" {
		t.Fatalf("disk order/names: %v, %v", bundle.Disk[0].Name, bundle.Disk[1].Name)
	}
	if len(bundle.Network) != 1 || bundle.Network[0].Name != "network_out" {
		t.Fatalf("network: %+v", bundle.Network)
	}
}
