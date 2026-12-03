package app

import (
	"strings"
	"testing"
)

func TestCloudinaryPublicID(t *testing.T) {
	cases := []struct {
		url, want string
		ok        bool
	}{
		{"https://res.cloudinary.com/demo/image/upload/v1733200000/family-tree/trees/t-a/abc123.jpg", "family-tree/trees/t-a/abc123", true},
		{"https://res.cloudinary.com/demo/image/upload/family-tree/trees/t-a/abc123.webp", "family-tree/trees/t-a/abc123", true},
		{"https://res.cloudinary.com/demo/image/upload/v1/family-tree/trees/t%2Da/x.png", "family-tree/trees/t-a/x", true},
		{"https://res.cloudinary.com/demo/image/upload/v1/family-tree/trees/t-a/../t-b/x.png", "", false},
		{"http://res.cloudinary.com/demo/image/upload/v1/family-tree/trees/t-a/x.png", "", false},
		{"https://evil.example/demo/image/upload/v1/family-tree/trees/t-a/x.png", "", false},
		{"https://res.cloudinary.com/demo/image/private/v1/family-tree/trees/t-a/x.png", "", false},
		{"/uploads/0193.jpg", "", false},
		{"", "", false},
	}
	for _, c := range cases {
		got, ok := cloudinaryPublicID(c.url)
		if got != c.want || ok != c.ok {
			t.Errorf("cloudinaryPublicID(%q) = %q, %v; want %q, %v", c.url, got, ok, c.want, c.ok)
		}
	}
	// A photo is only ever deleted from its own tree's folder.
	id, _ := cloudinaryPublicID("https://res.cloudinary.com/demo/image/upload/v1/family-tree/trees/t-b/x.png")
	if strings.HasPrefix(id, treePhotoPrefix("t-a")) {
		t.Error("tree t-b photo matched tree t-a's folder")
	}
	if strings.HasPrefix(treePhotoPrefix("t-a")+"x", treePhotoPrefix("t-ab")) {
		t.Error("folder prefix of t-ab matches t-a")
	}
}

// Without CLOUDINARY_URL (development, tests) the lifecycle hooks do nothing and never fail a request.
func TestPhotoLifecycleWithoutCloudinary(t *testing.T) {
	t.Setenv("CLOUDINARY_URL", "")
	deleteReplacedPhoto("t-a", "p-a1", "https://res.cloudinary.com/demo/image/upload/v1/family-tree/trees/t-a/x.png")
	deleteTreePhotos([]string{"t-a"})
	if err := CleanupOrphanPhotos(t.Context(), false, &strings.Builder{}); err == nil {
		t.Error("cleanup without CLOUDINARY_URL should refuse to run")
	}
}
