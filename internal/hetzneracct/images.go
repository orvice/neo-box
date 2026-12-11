package hetzneracct

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/hetznercloud/hcloud-go/v2/hcloud"

	"go.orx.me/apps/neo-box/internal/hetzner"
)

// ImageKind matches user-owned Hetzner image types.
type ImageKind string

const (
	ImageKindSnapshot ImageKind = "snapshot"
	ImageKindBackup   ImageKind = "backup"
)

// Image is a user-owned snapshot or backup image.
type Image struct {
	ID               int64
	Name             string
	Description      string
	Kind             ImageKind
	ImageSizeGB      float64
	DiskSizeGB       int64
	SourceServerID   int64
	SourceServerName string
	Created          time.Time
	Status           string
	Labels           map[string]string
}

func (a *Account) listImagesAll(ctx context.Context, types []hcloud.ImageType) ([]*hcloud.Image, error) {
	list, err := hetzner.AllPages(ctx, 50, func(ctx context.Context, page, perPage int) ([]*hcloud.Image, *hcloud.Response, error) {
		return a.api.HC.Image.List(ctx, hcloud.ImageListOpts{
			ListOpts: hcloud.ListOpts{Page: page, PerPage: perPage},
			Type:     types,
		})
	})
	if err != nil {
		return nil, a.classify(ctx, err)
	}
	return list, nil
}

// ListImages returns snapshots and backups only (never system or app catalog images).
func (a *Account) ListImages(ctx context.Context, query string, kindFilter ImageKind) ([]Image, error) {
	types := []hcloud.ImageType{hcloud.ImageTypeSnapshot, hcloud.ImageTypeBackup}
	switch kindFilter {
	case ImageKindSnapshot:
		types = []hcloud.ImageType{hcloud.ImageTypeSnapshot}
	case ImageKindBackup:
		types = []hcloud.ImageType{hcloud.ImageTypeBackup}
	}

	imgs, err := a.listImagesAll(ctx, types)
	if err != nil {
		return nil, a.classify(ctx, err)
	}

	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]Image, 0, len(imgs))
	for _, img := range imgs {
		if img == nil {
			continue
		}
		if img.Type == hcloud.ImageTypeSystem || img.Type == hcloud.ImageTypeApp {
			continue
		}
		row := imageFromHcloud(img)
		if q != "" && !imageMatchesQuery(row, q) {
			continue
		}
		out = append(out, row)
	}
	return out, nil
}

func imageFromHcloud(img *hcloud.Image) Image {
	row := Image{
		ID: img.ID, Name: img.Name, Description: img.Description,
		Kind: ImageKind(img.Type), ImageSizeGB: float64(img.ImageSize),
		DiskSizeGB: int64(img.DiskSize), Created: img.Created,
		Status: string(img.Status), Labels: img.Labels,
	}
	if img.CreatedFrom != nil {
		row.SourceServerID = img.CreatedFrom.ID
		row.SourceServerName = img.CreatedFrom.Name
	}
	return row
}

func imageMatchesQuery(img Image, q string) bool {
	if strings.Contains(strings.ToLower(img.Name), q) {
		return true
	}
	if strings.Contains(strings.ToLower(img.Description), q) {
		return true
	}
	if strings.Contains(strconv.FormatInt(img.SourceServerID, 10), q) {
		return true
	}
	if strings.Contains(strings.ToLower(img.SourceServerName), q) {
		return true
	}
	return labelValuesContain(img.Labels, q)
}
