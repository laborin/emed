package recovery

import (
	"errors"
	"os"
	"path/filepath"
	"sort"

	"github.com/laborin/emed/internal/logging"
)

// Orphan is a copy left by an emed that is not running anymore.
type Orphan struct {
	Document
	file string
}

// Orphans is a set of copies claimed by this process. Other emed instances
// can not see them until Release is called.
type Orphans struct {
	Items     []Orphan
	instances []*instance
}

// FindOrphans claims the copies under root accepted by match, oldest first.
// When a file has several copies only the newest one is returned, the others
// stay on disk and are offered another time.
func FindOrphans(root string, match func(Document) bool) (*Orphans, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return &Orphans{}, nil
		}
		return nil, err
	}

	found := &Orphans{}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		dir := filepath.Join(root, entry.Name())
		inst, err := lockInstance(dir, 0)
		if err != nil {
			if !errors.Is(err, errInUse) && !errors.Is(err, os.ErrNotExist) {
				logging.Warn("Could not check the recovery directory %s: %v", dir, err)
			}
			continue
		}

		items := inst.matching(match)
		if len(items) == 0 {
			if err := inst.release(); err != nil {
				logging.Warn("Could not release the recovery directory %s: %v", dir, err)
			}
			continue
		}
		found.Items = append(found.Items, items...)
		found.instances = append(found.instances, inst)
	}

	found.keepNewest()
	return found, nil
}

func (i *instance) matching(match func(Document) bool) []Orphan {
	paths, err := i.documents()
	if err != nil {
		logging.Warn("Could not list the recovery directory %s: %v", i.dir, err)
		return nil
	}

	var items []Orphan
	for _, path := range paths {
		doc, err := readDocument(path)
		if err != nil {
			logging.Warn("Ignoring the recovery copy %s: %v", path, err)
			continue
		}
		if match(doc) {
			items = append(items, Orphan{Document: doc, file: path})
		}
	}
	return items
}

func (o *Orphans) keepNewest() {
	sort.SliceStable(o.Items, func(i, j int) bool {
		return o.Items[i].SavedAt.Before(o.Items[j].SavedAt)
	})

	newest := make(map[string]int)
	for i, item := range o.Items {
		newest[item.Path] = i
	}
	var kept []Orphan
	for i, item := range o.Items {
		if item.Path == "" || newest[item.Path] == i {
			kept = append(kept, item)
		}
	}
	o.Items = kept
}

// Delete removes one copy from disk.
func (o *Orphans) Delete(item Orphan) error {
	err := os.Remove(item.file)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// Release gives up the claim. Copies that were not deleted are offered again
// the next time.
func (o *Orphans) Release() error {
	var err error
	for _, inst := range o.instances {
		err = errors.Join(err, inst.release())
	}
	o.instances = nil
	return err
}
