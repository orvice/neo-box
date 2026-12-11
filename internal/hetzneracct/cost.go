package hetzneracct

import (
	"math"
	"strconv"
	"strings"

	"github.com/hetznercloud/hcloud-go/v2/hcloud"
)

// MonthlyCostEstimate is a EUR net monthly estimate from live resources and pricing.
type MonthlyCostEstimate struct {
	Complete         bool
	TotalEURNet      float64
	ServersEURNet    float64
	BackupsEURNet    float64
	PrimaryIPv4EUR   float64
	VolumesEURNet    float64
	SnapshotsEURNet  float64
	LoadBalancersEUR float64
	FloatingIPsEUR   float64
}

// OverviewBillableInputs holds resource lists used for monthly cost estimates.
type OverviewBillableInputs struct {
	Servers        []*hcloud.Server
	Volumes        []*hcloud.Volume
	SnapshotImages []*hcloud.Image
	PrimaryIPs     []*hcloud.PrimaryIP
	FloatingIPs    []*hcloud.FloatingIP
	LoadBalancers  []*hcloud.LoadBalancer
}

// EstimateMonthlyCost computes EUR net monthly charges from pricing and resources.
func EstimateMonthlyCost(p hcloud.Pricing, in OverviewBillableInputs) MonthlyCostEstimate {
	e := MonthlyCostEstimate{Complete: true}
	backupPct := backupPercentage(p.ServerBackup.Percentage)

	for _, srv := range in.Servers {
		if srv == nil {
			continue
		}
		loc := ""
		if srv.Location != nil {
			loc = srv.Location.Name
		}
		typeName := ""
		if srv.ServerType != nil {
			typeName = srv.ServerType.Name
		}
		monthly := serverTypeMonthlyNet(p, typeName, loc)
		e.ServersEURNet += monthly
		if srv.BackupWindow != "" && monthly > 0 {
			e.BackupsEURNet += monthly * backupPct
		}
	}

	for _, vol := range in.Volumes {
		if vol == nil {
			continue
		}
		perGB, ok := priceNet(p.Volume.PerGBMonthly)
		if !ok {
			continue
		}
		e.VolumesEURNet += float64(vol.Size) * perGB
	}

	perGBSnap, ok := priceNet(p.Image.PerGBMonth)
	if ok {
		for _, img := range in.SnapshotImages {
			if img == nil || img.Type != hcloud.ImageTypeSnapshot {
				continue
			}
			e.SnapshotsEURNet += float64(img.ImageSize) * perGBSnap
		}
	}

	for _, pip := range in.PrimaryIPs {
		if pip == nil || pip.Type != hcloud.PrimaryIPTypeIPv4 {
			continue
		}
		loc := primaryIPLocation(pip)
		e.PrimaryIPv4EUR += primaryIPv4MonthlyNet(p, loc)
	}

	for _, fip := range in.FloatingIPs {
		if fip == nil {
			continue
		}
		loc := ""
		if fip.HomeLocation != nil {
			loc = fip.HomeLocation.Name
		}
		e.FloatingIPsEUR += floatingIPMonthlyNet(p, string(fip.Type), loc)
	}

	for _, lb := range in.LoadBalancers {
		if lb == nil {
			continue
		}
		loc := ""
		if lb.Location != nil {
			loc = lb.Location.Name
		}
		typeName := ""
		if lb.LoadBalancerType != nil {
			typeName = lb.LoadBalancerType.Name
		}
		e.LoadBalancersEUR += loadBalancerMonthlyNet(p, typeName, loc)
	}

	e.TotalEURNet = roundEUR(
		e.ServersEURNet + e.BackupsEURNet + e.PrimaryIPv4EUR + e.VolumesEURNet +
			e.SnapshotsEURNet + e.LoadBalancersEUR + e.FloatingIPsEUR,
	)
	e.ServersEURNet = roundEUR(e.ServersEURNet)
	e.BackupsEURNet = roundEUR(e.BackupsEURNet)
	e.PrimaryIPv4EUR = roundEUR(e.PrimaryIPv4EUR)
	e.VolumesEURNet = roundEUR(e.VolumesEURNet)
	e.SnapshotsEURNet = roundEUR(e.SnapshotsEURNet)
	e.LoadBalancersEUR = roundEUR(e.LoadBalancersEUR)
	e.FloatingIPsEUR = roundEUR(e.FloatingIPsEUR)
	return e
}

func backupPercentage(raw string) float64 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0.20
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0.20
	}
	return v / 100
}

func serverTypeMonthlyNet(p hcloud.Pricing, typeName, location string) float64 {
	for _, st := range p.ServerTypes {
		if st.ServerType == nil || !strings.EqualFold(st.ServerType.Name, typeName) {
			continue
		}
		if v, ok := locationMonthly(st.Pricings, location); ok {
			return v
		}
		if len(st.Pricings) > 0 {
			if n, ok := priceNet(st.Pricings[0].Monthly); ok {
				return n
			}
		}
	}
	return 0
}

func loadBalancerMonthlyNet(p hcloud.Pricing, typeName, location string) float64 {
	for _, lt := range p.LoadBalancerTypes {
		if lt.LoadBalancerType == nil || !strings.EqualFold(lt.LoadBalancerType.Name, typeName) {
			continue
		}
		if v, ok := locationMonthlyLB(lt.Pricings, location); ok {
			return v
		}
		if len(lt.Pricings) > 0 {
			if n, ok := priceNet(lt.Pricings[0].Monthly); ok {
				return n
			}
		}
	}
	return 0
}

func locationMonthly(prices []hcloud.ServerTypeLocationPricing, location string) (float64, bool) {
	for _, pr := range prices {
		if pr.Location != nil && strings.EqualFold(pr.Location.Name, location) {
			return priceNet(pr.Monthly)
		}
	}
	return 0, false
}

func locationMonthlyLB(prices []hcloud.LoadBalancerTypeLocationPricing, location string) (float64, bool) {
	for _, pr := range prices {
		if pr.Location != nil && strings.EqualFold(pr.Location.Name, location) {
			return priceNet(pr.Monthly)
		}
	}
	return 0, false
}

func primaryIPv4MonthlyNet(p hcloud.Pricing, location string) float64 {
	for _, pip := range p.PrimaryIPs {
		if !strings.EqualFold(pip.Type, "ipv4") {
			continue
		}
		for _, pr := range pip.Pricings {
			if strings.EqualFold(pr.Location, location) || location == "" {
				if n, ok := primaryPriceNet(pr.Monthly); ok {
					return n
				}
			}
		}
		if len(pip.Pricings) > 0 {
			if n, ok := primaryPriceNet(pip.Pricings[0].Monthly); ok {
				return n
			}
		}
	}
	return 0
}

func floatingIPMonthlyNet(p hcloud.Pricing, ipType, location string) float64 {
	for _, f := range p.FloatingIPs {
		if !strings.EqualFold(string(f.Type), ipType) {
			continue
		}
		for _, pr := range f.Pricings {
			if pr.Location != nil && strings.EqualFold(pr.Location.Name, location) {
				return priceNetOrZero(pr.Monthly)
			}
		}
		if len(f.Pricings) > 0 {
			return priceNetOrZero(f.Pricings[0].Monthly)
		}
	}
	return priceNetOrZero(p.FloatingIP.Monthly)
}

func primaryIPLocation(pip *hcloud.PrimaryIP) string {
	if pip.Location != nil {
		return pip.Location.Name
	}
	return ""
}

func primaryPriceNet(p hcloud.PrimaryIPPrice) (float64, bool) {
	s := strings.TrimSpace(p.Net)
	if s == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func priceNet(p hcloud.Price) (float64, bool) {
	s := strings.TrimSpace(p.Net)
	if s == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func priceNetOrZero(p hcloud.Price) float64 {
	v, ok := priceNet(p)
	if !ok {
		return 0
	}
	return v
}

func roundEUR(v float64) float64 {
	return math.Round(v*100) / 100
}
