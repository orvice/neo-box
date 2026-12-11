package hetzneracct

import (
	"context"

	"github.com/hetznercloud/hcloud-go/v2/hcloud"
)

// fetchPricing returns Hetzner's current net pricing in EUR.
func (a *Account) fetchPricing(ctx context.Context) (hcloud.Pricing, error) {
	p, _, err := a.api.HC.Pricing.Get(ctx)
	if err != nil {
		return hcloud.Pricing{}, a.classify(ctx, err)
	}
	return p, nil
}
