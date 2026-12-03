package app

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/cloudinary/cloudinary-go/v2"
	"github.com/cloudinary/cloudinary-go/v2/api"
	"github.com/cloudinary/cloudinary-go/v2/api/admin"
	"github.com/cloudinary/cloudinary-go/v2/api/uploader"
)

// Photo lifecycle on Cloudinary. A photo is a public asset under family-tree/trees/<treeId>/, so it has to be
// deleted there when nothing may show it any more: a replaced photo right away, and every photo of the trees an
// account deletion removes. People and trees deleted inside the app are kept as history (privacy policy), and so
// are their photos. Deletions run in the background: a slow Cloudinary must not hold up the request.

const cloudinaryTreesFolder = "family-tree/trees/"

// cloudinaryImageURL matches a delivery URL of an uploaded image: .../<cloud>/image/upload/[v123/]<public id>.<ext>
var cloudinaryImageURL = regexp.MustCompile(`^https://res\.cloudinary\.com/([^/]+)/image/upload/(?:v\d+/)?(.+)\.[A-Za-z0-9]+$`)

// cloudinaryPublicID returns the public ID of an image uploaded to Cloudinary, or false for any other URL.
func cloudinaryPublicID(photoURL string) (string, bool) {
	m := cloudinaryImageURL.FindStringSubmatch(photoURL)
	if m == nil {
		return "", false
	}
	id, err := url.PathUnescape(m[2])
	if err != nil || id == "" || strings.Contains(id, "..") {
		return "", false
	}
	return id, true
}

// treePhotoPrefix is the folder holding one tree's photos.
func treePhotoPrefix(treeID string) string { return cloudinaryTreesFolder + treeID + "/" }

func cloudinaryClient() *cloudinary.Cloudinary {
	raw := os.Getenv("CLOUDINARY_URL")
	if raw == "" {
		return nil
	}
	cld, err := cloudinary.NewFromURL(raw)
	if err != nil {
		slog.Warn("cloudinary client", "error", err)
		return nil
	}
	return cld
}

// deleteReplacedPhoto removes a person's previous photo after a new one was saved, unless another person of the
// tree (deleted ones included) still uses it. Only photos stored in this tree's folder are touched.
func deleteReplacedPhoto(treeID, personID, oldURL string) {
	id, ok := cloudinaryPublicID(oldURL)
	if !ok || !strings.HasPrefix(id, treePhotoPrefix(treeID)) {
		return
	}
	cld := cloudinaryClient()
	if cld == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		var others int64
		if err := DB.WithContext(ctx).Unscoped().Model(&personRow{}).
			Where("tree_id = ? AND photo_url = ? AND id <> ?", treeID, oldURL, personID).Count(&others).Error; err != nil || others > 0 {
			return
		}
		yes := true
		if _, err := cld.Upload.Destroy(ctx, uploader.DestroyParams{PublicID: id, ResourceType: "image", Invalidate: &yes}); err != nil {
			slog.Warn("delete replaced photo", "public_id", id, "error", err)
		}
	}()
}

// deleteTreePhotos removes every photo of trees that were deleted for good (account deletion).
func deleteTreePhotos(treeIDs []string) {
	cld := cloudinaryClient()
	if cld == nil || len(treeIDs) == 0 {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		yes := true
		for _, treeID := range treeIDs {
			params := admin.DeleteAssetsByPrefixParams{AssetType: api.Image, DeliveryType: api.Upload, Prefix: api.CldAPIArray{treePhotoPrefix(treeID)}, Invalidate: &yes}
			for range 50 { // at most 1000 assets per call
				res, err := cld.Admin.DeleteAssetsByPrefix(ctx, params)
				if err != nil || res.Error.Message != "" {
					slog.Warn("delete tree photos", "tree_id", treeID, "error", err, "cloudinary_error", errMessage(res))
					break
				}
				if !res.Partial || res.NextCursor == "" {
					break
				}
				params.NextCursor = res.NextCursor
			}
		}
	}()
}

func errMessage(res *admin.DeleteAssetsResult) string {
	if res == nil {
		return ""
	}
	return res.Error.Message
}

// CleanupOrphanPhotos lists photos under family-tree/trees/ that no person row refers to (deleted people
// included) and, with apply, deletes them. Photos younger than a day are skipped: their person may still be
// saving. Run it once for photos orphaned before this lifecycle existed (replaced photos, deleted accounts).
func CleanupOrphanPhotos(ctx context.Context, apply bool, out io.Writer) error {
	cld := cloudinaryClient()
	if cld == nil {
		return fmt.Errorf("CLOUDINARY_URL is not set")
	}
	var urls []string
	if err := DB.WithContext(ctx).Unscoped().Model(&personRow{}).
		Where("photo_url IS NOT NULL AND photo_url <> ''").Pluck("photo_url", &urls).Error; err != nil {
		return err
	}
	used := make(map[string]bool, len(urls))
	for _, u := range urls {
		if id, ok := cloudinaryPublicID(u); ok {
			used[id] = true
		}
	}

	cutoff := time.Now().Add(-24 * time.Hour)
	var orphans []string
	scanned := 0
	params := admin.AssetsParams{AssetType: api.Image, DeliveryType: "upload", Prefix: cloudinaryTreesFolder, MaxResults: 500}
	for {
		res, err := cld.Admin.Assets(ctx, params)
		if err != nil {
			return err
		}
		if res.Error.Message != "" {
			return fmt.Errorf("cloudinary: %s", res.Error.Message)
		}
		for _, a := range res.Assets {
			scanned++
			if !used[a.PublicID] && a.CreatedAt.Before(cutoff) {
				orphans = append(orphans, a.PublicID)
			}
		}
		if res.NextCursor == "" {
			break
		}
		params.NextCursor = res.NextCursor
	}
	fmt.Fprintf(out, "photos under %s: %d, referenced by people: %d, orphaned (older than a day): %d\n", cloudinaryTreesFolder, scanned, len(used), len(orphans))
	if !apply {
		for i, id := range orphans {
			if i == 20 {
				fmt.Fprintf(out, "  ... and %d more\n", len(orphans)-20)
				break
			}
			fmt.Fprintf(out, "  would delete %s\n", id)
		}
		fmt.Fprintln(out, "dry run: nothing deleted; rerun with -apply to delete them")
		return nil
	}
	yes := true
	deleted := 0
	for start := 0; start < len(orphans); start += 100 {
		batch := orphans[start:min(start+100, len(orphans))]
		res, err := cld.Admin.DeleteAssets(ctx, admin.DeleteAssetsParams{AssetType: api.Image, DeliveryType: api.Upload, PublicIDs: batch, Invalidate: &yes})
		if err != nil {
			return err
		}
		if res.Error.Message != "" {
			return fmt.Errorf("cloudinary: %s", res.Error.Message)
		}
		deleted += len(batch)
	}
	fmt.Fprintf(out, "deleted %d orphaned photos\n", deleted)
	return nil
}
