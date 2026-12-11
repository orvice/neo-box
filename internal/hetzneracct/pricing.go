package hetzneracct

import (
	"context"
	"strconv"
	"strings"
)

// volumePricePerGBMonth returns the EUR net monthly price per gibibyte for volumes.
// The second return is false when pricing could not be read.
func (a *Account) volumePricePerGBMonth(ctx context.Context) (float64, bool) {
	pricing, _, err := a.api.HC.Pricing.Get(ctx)
	if err != nil {
		return 0, false
	}
	net, err := parsePriceNet(pricing.Volume.PerGBMonthly.Net)
	if err != nil {
		return 0, false
	}
	return net, true
}

func parsePriceNet(s string) (float64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, strconv.ErrSyntax
	}
	return strconv.ParseFloat(s, 64)
}
