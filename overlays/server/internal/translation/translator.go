package translation

import (
	"bytes"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// Translator serves Bunker's own banners: list requests get the original
// list.bin with the banners' entries and a higher revision, and those banners
// are served from their own folder. Everything else, and everything while no
// banners could be built, passes through untouched.
type Translator struct {
	buildsDir, bannersDir    string
	statePath                string
	assetsRevision, listPath string
	packFile                 func(name string) ([]byte, error) // a file of the notice pack

	mu       sync.Mutex
	ready    bool   // list.bin was read
	listMD5  string // of the original list.bin
	original uint64 // its revision
	served   bool   // a patched list was served at least once
	done     chan struct{}
	banners  *Banners // Bunker's own banners (banners.go), added to every list served
}

// New keeps the banners under <assetRoot>/translation/banners and the served
// revision in <dataRoot>/translation-state.json. platform ("android" or
// "ios") picks the platform's tree (revisions/0/<platform>/) when it has a
// list.bin, else the shared tree, as the server's own list serving does.
func New(assetRoot, dataRoot, platform string) *Translator {
	assets := filepath.Join(assetRoot, "assets", "revisions", "0")
	if _, err := os.Stat(filepath.Join(assets, platform, "list.bin")); platform != "" && err == nil {
		assets = filepath.Join(assets, platform)
	}
	list := filepath.Join(assets, "list.bin")
	return &Translator{
		buildsDir:      filepath.Join(assetRoot, "translation", "build"),
		bannersDir:     filepath.Join(assetRoot, "translation", "banners"),
		statePath:      filepath.Join(dataRoot, "translation-state.json"),
		assetsRevision: assets,
		listPath:       list,
		done:           make(chan struct{}),
	}
}

// Start reads list.bin and builds the banners from the notice pack, if any.
func (t *Translator) Start() {
	defer close(t.done)
	info, err := readListInfo(t.listPath, filepath.Join(filepath.Dir(t.buildsDir), "list-cache.json"))
	if err != nil {
		log.Printf("[Translation] off: %v", err)
		return
	}
	t.original, t.listMD5 = info.Revision, info.MD5
	t.ready = true
	if b, err := buildBanners(t.assetsRevision, t.listPath, t.listMD5, t.bannersDir, t.packFile); err != nil {
		log.Printf("[Banners] off: %v", err)
	} else {
		t.banners = b
	}
}

// bannerMark joins the banners' fingerprint into the state file.
const bannerMark = "+banners:"

// UseNoticePack gives the notice pack's files to the banners (before Start).
func (t *Translator) UseNoticePack(file func(name string) ([]byte, error)) { t.packFile = file }

// wait returns once Start has finished.
func (t *Translator) wait() { <-t.done }

func isListPath(path string) bool {
	return strings.HasPrefix(path, "/v1/list/") || (strings.HasPrefix(path, "/v2/") && strings.Contains(path, "/list/"))
}

// requestedRevision is the revision the game last stored, the list request's
// last path segment (/v1/list/<version>/<revision>); 0 when there is none.
func requestedRevision(path string) uint64 {
	n, err := strconv.ParseUint(path[strings.LastIndex(path, "/")+1:], 10, 64)
	if err != nil {
		return 0
	}
	return n
}

// assetObject is the object id of an asset bundle request (…/unso-<v>-assetbundle/<id>).
func assetObject(path string) (string, bool) {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	for i, p := range parts {
		if strings.HasPrefix(p, "unso-") && strings.HasSuffix(p, "-assetbundle") && i+1 < len(parts) && parts[i+1] != "" {
			return parts[i+1], true
		}
	}
	return "", false
}

type captureWriter struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (c *captureWriter) Header() http.Header         { return c.header }
func (c *captureWriter) WriteHeader(status int)      { c.status = status }
func (c *captureWriter) Write(b []byte) (int, error) { return c.body.Write(b) }

// Wrap serves list and asset requests for the banners and passes the rest to next.
func (t *Translator) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isListPath(r.URL.Path) {
			t.serveList(w, r, next)
			return
		}
		if id, ok := assetObject(r.URL.Path); ok && t.serveAsset(w, r, id) {
			return
		}
		next.ServeHTTP(w, r)
	})
}

// serveList answers a list request, adding the banners' entries.
func (t *Translator) serveList(w http.ResponseWriter, r *http.Request, next http.Handler) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.ready {
		next.ServeHTTP(w, r)
		return
	}
	requested := requestedRevision(r.URL.Path)
	if _, err := os.Stat(t.statePath); t.banners == nil && errors.Is(err, os.ErrNotExist) && requested <= t.original {
		next.ServeHTTP(w, r) // no banners yet: the list as it always was
		return
	}
	c := &captureWriter{header: http.Header{}, status: http.StatusOK}
	next.ServeHTTP(c, r)
	body := c.body.Bytes()
	if c.status == http.StatusOK {
		fingerprint, added := "none:"+t.listMD5, [][]byte(nil)
		if t.banners != nil {
			// Never "none:": a list with banners must go above the game's.
			fingerprint = strings.TrimPrefix(fingerprint, "none:") + bannerMark + t.banners.ID
			added = t.banners.Added
		}
		revision, err := ServedRevision(t.statePath, t.original, requested, fingerprint)
		if err == nil {
			if body, err = PatchList(body, revision, nil, added); err == nil {
				t.served = true
				log.Printf("[Translation] list revision %d with banners", revision)
			}
		}
		if err != nil {
			log.Printf("[Translation] list served unchanged: %v", err)
		}
	}
	for k, v := range c.header {
		w.Header()[k] = v
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(c.status)
	w.Write(body)
}

// File is a banner asset bundle that the list the game holds names, with its
// md5, so OctoLinks can link the game's download to it.
func (t *Translator) File(objectID string) (path, md5 string, ok bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if b := t.banners; b != nil {
		if e, found := b.Entries[objectID]; found {
			return filepath.Join(t.bannersDir, b.ID, objectID+".assetbundle"), e.MD5, true
		}
	}
	return "", "", false
}

// serveAsset sends a banner named by the list the game holds (the last one
// served); false when that list names none.
func (t *Translator) serveAsset(w http.ResponseWriter, r *http.Request, id string) bool {
	t.mu.Lock()
	var dir string
	// A banner's object id names its bytes, so a game asking for it was given a list naming them.
	if b := t.banners; b != nil {
		if _, ok := b.Entries[id]; ok {
			dir = filepath.Join(t.bannersDir, b.ID)
		}
	}
	t.mu.Unlock()
	if dir == "" {
		return false
	}
	f, err := os.Open(filepath.Join(dir, id+".assetbundle"))
	if err != nil {
		return false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return false
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeContent(w, r, id+".assetbundle", info.ModTime(), f)
	return true
}
