package hetzner

import (
	"context"

	"github.com/hetznercloud/hcloud-go/v2/hcloud"
)

const defaultListPerPage = 50

// AllPages collects items from every page of a Hetzner list endpoint.
// list is called with 1-based page numbers and a positive perPage.
func AllPages[T any](ctx context.Context, perPage int, list func(ctx context.Context, page, perPage int) ([]*T, *hcloud.Response, error)) ([]*T, error) {
	if perPage <= 0 {
		perPage = defaultListPerPage
	}
	page := 1
	var all []*T
	for {
		items, resp, err := list(ctx, page, perPage)
		if err != nil {
			return nil, err
		}
		all = append(all, items...)
		if resp == nil || resp.Meta.Pagination == nil || resp.Meta.Pagination.NextPage == 0 {
			return all, nil
		}
		page = resp.Meta.Pagination.NextPage
	}
}
