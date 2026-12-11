package hetznertest

import (
	"net/http"

	"github.com/hetznercloud/hcloud-go/v2/hcloud/schema"
)

func overviewOf(proj *Project) OverviewData {
	if proj == nil {
		return OverviewData{Pricing: DefaultOverviewPricing()}
	}
	if proj.Overview != nil {
		return *proj.Overview
	}
	return OverviewData{Pricing: projectPricing(proj)}
}

func projectPricing(proj *Project) schema.Pricing {
	if proj.Pricing != nil {
		return *proj.Pricing
	}
	return DefaultOverviewPricing()
}

func listPaged[T any](w http.ResponseWriter, r *http.Request, items []T, key string) {
	page, perPage := pageParams(r)
	meta := paginateSlice(page, perPage, len(items))
	start := (page - 1) * perPage
	if start > len(items) {
		start = len(items)
	}
	end := start + perPage
	if end > len(items) {
		end = len(items)
	}
	writeJSON(w, http.StatusOK, map[string]any{key: items[start:end], "meta": meta})
}

func paginateSlice(page, perPage, total int) map[string]any {
	last := 1
	if perPage > 0 && total > 0 {
		last = (total + perPage - 1) / perPage
	}
	next := 0
	if page*perPage < total {
		next = page + 1
	}
	return map[string]any{
		"pagination": map[string]any{
			"page":          page,
			"per_page":      perPage,
			"previous_page": max(1, page-1),
			"next_page":     next,
			"last_page":     last,
			"total_entries": total,
		},
	}
}
