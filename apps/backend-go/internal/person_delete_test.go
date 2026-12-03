package app

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// mentionsPerson reports whether a response body names the person anywhere (as _id, from or to).
func mentionsPerson(r response, id string) bool {
	b, _ := json.Marshal(r.Body)
	return strings.Contains(string(b), `"`+id+`"`)
}

// A deleted person must not stay readable through a relative's relationships, a family or the export.
func TestDeletedPersonHiddenFromMembers(t *testing.T) {
	resetDB(t)
	// pA1 and pA2 are spouses (r1/r2) and fA2 is pA2's family; alice owns tree A and dave is a viewer.
	if r := call(t, alice, "DELETE", "/api/trees/"+treeA+"/people/"+pA2, nil); r.Status != 200 {
		t.Fatalf("delete pA2 = %d", r.Status)
	}
	assertDeletedPersonHidden(t, pA2)

	// Rows left by deletions made before relationships were removed with the person stay hidden too.
	resetDB(t)
	if err := DB.Exec("UPDATE people SET deleted_at = now() WHERE id = ?", pA2).Error; err != nil {
		t.Fatal(err)
	}
	bumpTreeCache(context.Background(), treeA)
	assertDeletedPersonHidden(t, pA2)
}

func assertDeletedPersonHidden(t *testing.T, deleted string) {
	t.Helper()
	reads := []struct{ user, path string }{
		{dave, "/api/trees/" + treeA + "/people"},
		{dave, "/api/trees/" + treeA + "/people?limit=50"},
		{dave, "/api/trees/" + treeA + "/people/" + pA1 + "/relationships"},
		{dave, "/api/trees/" + treeA + "/families"},
		{alice, "/api/trees/" + treeA + "/export?format=json"},
	}
	for _, rd := range reads {
		r := call(t, rd.user, "GET", rd.path, nil)
		if r.Status != 200 {
			t.Fatalf("GET %s = %d", rd.path, r.Status)
		}
		if mentionsPerson(r, deleted) {
			t.Errorf("GET %s still returns the deleted person %s", rd.path, deleted)
		}
	}
}
