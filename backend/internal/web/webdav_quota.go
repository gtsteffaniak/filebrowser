package web

import (
	"encoding/xml"
	"errors"
	"net/http"
	"path"
	"strconv"
	"sync"
	"time"

	"github.com/gtsteffaniak/go-logger/logger"
	"golang.org/x/net/webdav"

	"github.com/gtsteffaniak/filebrowser/backend/internal/adapters/fs/fileutils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

// webDAVQuotaTTL is the minimum time between two capacity probes of a source,
// whether the previous probe succeeded or failed.
const webDAVQuotaTTL = 2 * time.Second

// webDAVQuotaUsage is the capacity of the filesystem holding a source root, in bytes.
type webDAVQuotaUsage struct {
	used      uint64
	available uint64
}

// probeWebDAVQuota measures only the filesystem holding root; nested mounts are
// never touched. In statfs terms (GetDiskFreeSpaceEx on Windows):
//
//	available = Bavail * block size (free to unprivileged users)
//	used      = (Blocks - Bavail) * block size
//
// used therefore includes blocks reserved for root. The two values come from
// separate calls and the filesystem may be written to in between, so
// used + available only approximates the partition size.
func probeWebDAVQuota(root string) (webDAVQuotaUsage, error) {
	available, err := fileutils.GetFreeSpace(root)
	if err != nil {
		return webDAVQuotaUsage{}, err
	}
	used, err := fileutils.GetPartitionUsed(root)
	if err != nil {
		return webDAVQuotaUsage{}, err
	}
	if used == 0 && available == 0 {
		// Reporting this would make clients believe the disk is full.
		return webDAVQuotaUsage{}, errors.New("filesystem reports no capacity")
	}
	return webDAVQuotaUsage{used: used, available: available}, nil
}

// webDAVQuotaCache keeps the last valid measurement per source root.
type webDAVQuotaCache struct {
	mu      sync.Mutex // guards entries only, never held while probing
	entries map[string]*webDAVQuotaEntry
	probe   func(root string) (webDAVQuotaUsage, error)
	now     func() time.Time
}

type webDAVQuotaEntry struct {
	mu          sync.Mutex // guards the fields below, never held while probing
	probing     bool       // a probe is running; only one at a time, so samples are stored in order
	lastAttempt time.Time
	usage       webDAVQuotaUsage
	valid       bool
	failing     bool
}

var webDAVQuota = newWebDAVQuotaCache(probeWebDAVQuota)

func newWebDAVQuotaCache(probe func(string) (webDAVQuotaUsage, error)) *webDAVQuotaCache {
	return &webDAVQuotaCache{
		entries: make(map[string]*webDAVQuotaEntry),
		probe:   probe,
		now:     time.Now,
	}
}

// get returns the usage of root, probing at most once per webDAVQuotaTTL. A
// failed probe keeps the last valid value; ok is false if there is none. Callers
// arriving during a probe get the last valid value without waiting for it.
func (c *webDAVQuotaCache) get(root string) (usage webDAVQuotaUsage, ok bool) {
	c.mu.Lock()
	entry := c.entries[root]
	if entry == nil {
		entry = &webDAVQuotaEntry{}
		c.entries[root] = entry
	}
	c.mu.Unlock()

	entry.mu.Lock()
	defer entry.mu.Unlock()
	fresh := !entry.lastAttempt.IsZero() && c.now().Sub(entry.lastAttempt) < webDAVQuotaTTL
	if fresh || entry.probing {
		return entry.usage, entry.valid
	}

	entry.probing = true
	// Deferred so that a panicking probe cannot block the source forever.
	defer func() { entry.probing = false }()
	measured, err := func() (webDAVQuotaUsage, error) {
		entry.mu.Unlock()
		defer entry.mu.Lock()
		return c.probe(root)
	}()

	entry.lastAttempt = c.now()
	if err == nil {
		entry.usage, entry.valid = measured, true
	} else if !entry.failing {
		// Log once per outage, not once per request or retry.
		logger.Warningf("webdav quota: cannot read capacity of %s: %v", root, err)
	}
	entry.failing = err != nil
	return entry.usage, entry.valid
}

// DeadProps exposes the filesystem capacity (RFC 4331) on the source root, for
// users scoped to the whole source. The webdav library has no hook for extra
// live properties, so they are served through its dead property interface.
func (ff *filteredFile) DeadProps() (map[xml.Name]webdav.Property, error) {
	// The library passes "" for a root URL without a trailing slash.
	if !ff.isDir || path.Clean("/"+ff.requestPath) != "/" {
		return nil, nil
	}
	// This setting hides disk usage from every client, see Index.SetUsage.
	if settings.Config.Frontend.DisableUsedPercentage {
		return nil, nil
	}
	userScope, err := ff.fs.user.GetScopeForSourceName(ff.fs.source)
	if err != nil || userScope != "/" {
		return nil, nil
	}
	idx := indexing.GetIndex(ff.fs.source)
	if idx == nil {
		return nil, nil
	}
	usage, ok := webDAVQuota.get(idx.Path)
	if !ok {
		return nil, nil
	}
	props := make(map[xml.Name]webdav.Property, 2)
	for local, value := range map[string]uint64{
		"quota-used-bytes":      usage.used,
		"quota-available-bytes": usage.available,
	} {
		name := xml.Name{Space: "DAV:", Local: local}
		props[name] = webdav.Property{XMLName: name, InnerXML: strconv.AppendUint(nil, value, 10)}
	}
	return props, nil
}

// Patch completes webdav.DeadPropsHolder and refuses every change, as the library
// does for files without dead properties. COPY calls it with no properties, which
// must succeed.
func (ff *filteredFile) Patch(patches []webdav.Proppatch) ([]webdav.Propstat, error) {
	forbidden := webdav.Propstat{Status: http.StatusForbidden}
	for _, patch := range patches {
		for _, prop := range patch.Props {
			forbidden.Props = append(forbidden.Props, webdav.Property{XMLName: prop.XMLName})
		}
	}
	if len(forbidden.Props) == 0 {
		return nil, nil
	}
	return []webdav.Propstat{forbidden}, nil
}
