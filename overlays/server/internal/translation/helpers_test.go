package translation

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

const uiID, giftID = "vqZsA7", "i9kb1A"

type roots struct{ asset, data string }

// newRoots is an assetRoot with the sample list.bin and two text bundles in
// the shared tree, and an empty dataRoot.
func newRoots(t *testing.T) roots { return newRootsIn(t, "") }

// newRootsIn puts them in a platform's tree (revisions/0/<platform>/…) instead.
func newRootsIn(t *testing.T, platform string) roots {
	r := roots{asset: t.TempDir(), data: t.TempDir()}
	rev := filepath.Join(r.asset, "assets/revisions/0", platform)
	list, _ := sampleList()
	for path, data := range map[string][]byte{
		"list.bin":                             list,
		"assetbundle/text/en/ui.assetbundle":   []byte("ui"),
		"assetbundle/text/en/gift.assetbundle": []byte("gift"),
	} {
		file := filepath.Join(rev, path)
		os.MkdirAll(filepath.Dir(file), 0755)
		if err := os.WriteFile(file, data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

// next stands for the CDN: the list file for list paths, "ORIGINAL" for anything else.
func next(r roots) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if isListPath(req.URL.Path) {
			data, err := os.ReadFile(filepath.Join(r.asset, "assets/revisions/0/list.bin"))
			for _, platform := range []string{"android", "ios"} {
				if err != nil {
					data, err = os.ReadFile(filepath.Join(r.asset, "assets/revisions/0", platform, "list.bin"))
				}
			}
			w.Header().Set("Content-Type", "application/x-protobuf")
			w.Write(data)
			return
		}
		io.WriteString(w, "ORIGINAL")
	})
}

func get(t *testing.T, h http.Handler, path string) []byte {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
	if rec.Code != 200 {
		t.Fatalf("%s: status %d", path, rec.Code)
	}
	body := rec.Body.Bytes()
	if n := rec.Header().Get("Content-Length"); n != "" && n != strconv.Itoa(len(body)) {
		t.Fatalf("%s: Content-Length %s for %d bytes", path, n, len(body))
	}
	return body
}

// listOf parses a served list into a revision and its entries by object ID.
func listOf(t *testing.T, body []byte) (uint64, map[string]Entry) {
	t.Helper()
	revision, entries, err := ParseList(body)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]Entry{}
	for _, e := range entries {
		byID[e.ObjectID] = e
	}
	return revision, byID
}

const listURL = "/v1/list/300116832/817"
const uiURL = "/rrrrr/unso-1-assetbundle/" + uiID + "?generation=1&alt=media"

// dumpRevision is an extracted revisions/0 (ARCHIVE_DUMP), or the test is skipped.
func dumpRevision(t *testing.T) string {
	dump := os.Getenv("ARCHIVE_DUMP")
	if dump == "" {
		t.Skip("set ARCHIVE_DUMP to an extracted revisions/0")
	}
	return dump
}
