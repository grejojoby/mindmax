package vault

import (
	"bytes"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/google/uuid"
)

type diskRecord struct {
	id, path, missing         string
	digest                    []byte
	project, duplicate, trash bool
}

type diskIndex struct {
	byID          map[string]diskRecord
	before, after manifest
}

func (d diskIndex) bind(items []discovered) {
	mapping := map[string]string{}
	paths := map[string]diskRecord{}
	identities := map[[2]uint64][]diskRecord{}
	digests := map[Digest][]diskRecord{}
	present := map[string]bool{}
	sources := map[string]*Digest{}
	used := map[string]bool{}
	for _, item := range items {
		present[item.Path] = true
		sources[filepath.ToSlash(item.Path)] = item.Digest
	}
	for _, prior := range d.byID {
		if prior.trash {
			used[prior.id] = true
			continue
		}
		path := prior.path
		if prior.missing != "" {
			path = prior.missing
		}
		if existing, ok := paths[path]; !ok || existing.missing != "" && prior.missing == "" {
			paths[path] = prior
		}
		if stamp, ok := d.before[path]; ok && stamp.id != [2]uint64{} {
			identities[stamp.id] = append(identities[stamp.id], prior)
		}
		if len(prior.digest) == len(Digest{}) {
			var sum Digest
			copy(sum[:], prior.digest)
			digests[sum] = append(digests[sum], prior)
		}
	}
	// First claim every declared UUID for its original path (if present).
	// A sync copy can sort before the original without taking over its note.
	claim := map[string]int{}
	for i, item := range items {
		if item.Project {
			continue
		}
		if id := declaredID(item); id != "" && !used[id] && !d.byID[id].project {
			prior := paths[item.Path]
			if prior.id != id && (prior.duplicate || namedConflict(item.Path) || numberedCopy(item.Path, item.Digest, sources)) {
				continue
			}
			old, exists := claim[id]
			if !exists || preferredCopy(item, paths, id) > preferredCopy(items[old], paths, id) {
				claim[id] = i
			}
		}
	}
	for id, i := range claim {
		mapping[items[i].ID] = id
		used[id] = true
	}
	for _, item := range items {
		if _, ok := mapping[item.ID]; ok {
			continue
		}
		id := ""
		declared := declaredID(item)
		canReuse := func(prior diskRecord) bool {
			return prior.id != "" && !used[prior.id] && prior.project == item.Project &&
				(declared == "" || prior.duplicate || prior.id == declared)
		}
		if prior := paths[item.Path]; canReuse(prior) {
			id = prior.id
		}
		if id == "" && declared == "" {
			if current, ok := d.after[item.Path]; ok {
				id = uniqueMoved(identities[current.id], present, canReuse)
			}
			if id == "" && item.Digest != nil {
				id = uniqueMoved(digests[*item.Digest], present, canReuse)
			}
		}
		if id == "" {
			id = item.ID
			if _, exists := d.byID[id]; exists || used[id] {
				id = uuid.NewString()
			}
		}
		mapping[item.ID] = id
		used[id] = true
	}
	for i := range items {
		entry := &items[i]
		id := mapping[entry.ID]
		entry.ID = id
		entry.ParentID = mapping[entry.ParentID]
		entry.ProjectID = mapping[entry.ProjectID]
		declared := declaredID(*entry)
		entry.DuplicateID = declared != "" && declared != id
		if entry.DiskConflict == "" && !entry.Project && (entry.DuplicateID || namedConflict(entry.Path) || numberedCopy(entry.Path, entry.Digest, sources)) {
			entry.DiskConflict = "copy"
		}
	}
}

func uniqueMoved(priors []diskRecord, present map[string]bool, eligible func(diskRecord) bool) string {
	var id string
	for _, prior := range priors {
		if present[prior.path] || !eligible(prior) {
			continue
		}
		if id != "" {
			return ""
		}
		id = prior.id
	}
	return id
}

func declaredID(item discovered) string {
	if item.File == nil {
		return ""
	}
	id, err := uuid.Parse(item.File.Meta.ID)
	if err != nil || id.String() != strings.ToLower(item.File.Meta.ID) {
		return ""
	}
	return id.String()
}

func preferredCopy(item discovered, paths map[string]diskRecord, id string) int {
	prior := paths[item.Path]
	switch {
	case prior.id == id:
		return 3
	case !prior.duplicate && !namedConflict(item.Path):
		return 2
	case !prior.duplicate:
		return 1
	default:
		return 0
	}
}

func namedConflict(path string) bool {
	base := strings.ToLower(filepath.Base(path))
	return strings.Contains(base, "conflicted copy") || strings.Contains(base, "conflict copy") ||
		strings.Contains(base, ".sync-conflict-") || strings.Contains(base, ".conflict-")
}

func sameDigest(sum *Digest, old []byte) bool {
	if sum == nil {
		return len(old) == 0
	}
	return bytes.Equal(sum[:], old)
}

var copySuffix = regexp.MustCompile(`(?i) (?:\([1-9][0-9]*\)|[2-9][0-9]*)$`)

func numberedCopy(path string, digest *Digest, sources map[string]*Digest) bool {
	if digest == nil {
		return false
	}
	ext := filepath.Ext(path)
	stem := strings.TrimSuffix(path, ext)
	base := copySuffix.ReplaceAllString(stem, "")
	if base == stem {
		return false
	}
	original := sources[filepath.ToSlash(base+ext)]
	return original != nil && *original == *digest
}
