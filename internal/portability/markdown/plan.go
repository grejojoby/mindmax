package markdown

import (
	"path"
	"sort"
	"strings"
)

// Item is one note the import will create. A folder becomes a note too, so the tree keeps its
// shape: it holds the folder's own index file when there is one and is empty otherwise.
type Item struct {
	Path   string // the file path, or the folder path for a folder note
	Source string // Markdown file to convert; "" for a folder with no index file
	Name   string // file or folder name, the title fallback
	Folder bool
	Parent int // index into Plan.Items, -1 at the top level
}

// Plan is the ordered set of notes to create (parents before children) and the files that may
// be attached. It is pure data: building it touches no storage.
type Plan struct {
	Items  []Item
	Assets []string // every non-Markdown file, sorted
	// Root is the single top-level folder that was removed from every path, if any.
	Root string

	noteByPath map[string]int // Markdown file or folder path -> item
	noteFold   map[string][]int
	assetSet   map[string]bool
	assetFold  map[string][]string
}

func isMarkdown(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".md", ".markdown":
		return true
	}
	return false
}

func fold(s string) string { return strings.ToLower(s) }

func stem(name string) string { return strings.TrimSuffix(name, path.Ext(name)) }

// NewPlan lays out clean slash-separated relative file paths (as the archive reader returns
// them). The order of the input does not matter: output is deterministic.
func NewPlan(files []string) *Plan {
	p := &Plan{noteByPath: map[string]int{}, noteFold: map[string][]int{}, assetSet: map[string]bool{}, assetFold: map[string][]string{}}
	files = append([]string(nil), files...)
	sort.Strings(files)
	files, p.Root = stripRoot(files)

	mdByDir := map[string][]string{} // dir -> Markdown file names
	subdirs := map[string]map[string]bool{}
	hasNotes := map[string]bool{} // dir has Markdown somewhere beneath it
	for _, f := range files {
		if !isMarkdown(f) {
			p.Assets = append(p.Assets, f)
			p.assetSet[f] = true
			p.assetFold[fold(f)] = append(p.assetFold[fold(f)], f)
			continue
		}
		dir := path.Dir(f)
		if dir == "." {
			dir = ""
		}
		mdByDir[dir] = append(mdByDir[dir], path.Base(f))
		for d := dir; d != ""; d = parentDir(d) {
			hasNotes[d] = true
			pd := parentDir(d)
			if subdirs[pd] == nil {
				subdirs[pd] = map[string]bool{}
			}
			subdirs[pd][path.Base(d)] = true
		}
	}

	var emit func(dir string, parent int, consumed map[string]bool)
	emit = func(dir string, parent int, consumed map[string]bool) {
		names := make([]string, 0, len(subdirs[dir]))
		for d := range subdirs[dir] {
			if hasNotes[join(dir, d)] {
				names = append(names, d)
			}
		}
		sort.Strings(names)
		// Decide each folder's own note before emitting files, so a sibling "Topic.md" beside a
		// "Topic/" folder is claimed by the folder instead of becoming a second note.
		source := map[string]string{}
		for _, d := range names {
			full := join(dir, d)
			if index := folderIndex(mdByDir[full], d); index != "" {
				source[d] = join(full, index)
				continue
			}
			for _, sib := range mdByDir[dir] {
				if fold(stem(sib)) == fold(d) && !consumed[join(dir, sib)] {
					source[d] = join(dir, sib)
					consumed[source[d]] = true
					break
				}
			}
		}
		for _, name := range mdByDir[dir] {
			if full := join(dir, name); !consumed[full] {
				p.add(Item{Path: full, Source: full, Name: name, Parent: parent})
			}
		}
		for _, d := range names {
			full := join(dir, d)
			id := p.add(Item{Path: full, Source: source[d], Name: d, Folder: true, Parent: parent})
			emit(full, id, map[string]bool{source[d]: true})
		}
	}
	emit("", -1, map[string]bool{})
	sort.Strings(p.Assets)
	return p
}

func (p *Plan) add(it Item) int {
	p.Items = append(p.Items, it)
	i := len(p.Items) - 1
	p.noteByPath[it.Path] = i
	p.noteFold[fold(it.Path)] = append(p.noteFold[fold(it.Path)], i)
	if it.Source != "" && it.Source != it.Path {
		p.noteByPath[it.Source] = i
		p.noteFold[fold(it.Source)] = append(p.noteFold[fold(it.Source)], i)
	}
	return i
}

func join(dir, name string) string {
	if dir == "" {
		return name
	}
	return dir + "/" + name
}

func parentDir(d string) string {
	i := strings.LastIndexByte(d, '/')
	if i < 0 {
		return ""
	}
	return d[:i]
}

// folderIndex picks the Markdown file inside a folder that stands for the folder itself.
func folderIndex(names []string, folder string) string {
	for _, want := range []string{"index", "readme", fold(folder)} {
		for _, n := range names {
			if fold(stem(n)) == want {
				return n
			}
		}
	}
	return ""
}

// stripRoot removes the folder every path lives in, as zips of a folder usually have one.
func stripRoot(files []string) ([]string, string) {
	if len(files) == 0 {
		return files, ""
	}
	first, _, nested := strings.Cut(files[0], "/")
	if !nested {
		return files, ""
	}
	for _, f := range files {
		head, _, ok := strings.Cut(f, "/")
		if !ok || head != first {
			return files, ""
		}
	}
	out := make([]string, len(files))
	for i, f := range files {
		out[i] = strings.TrimPrefix(f, first+"/")
	}
	return out, first
}

// Resolver resolves links found in item i's file. ids[j] is the note ID created for Items[j],
// or "" while it does not exist; links to such notes stay unresolved.
func (p *Plan) Resolver(i int, ids []string) Resolver {
	dir := ""
	if src := p.Items[i].Source; src != "" {
		dir = parentDir(src)
	} else {
		dir = p.Items[i].Path
	}
	return &planResolver{p: p, dir: dir, ids: ids}
}

type planResolver struct {
	p   *Plan
	dir string
	ids []string
}

func (r *planResolver) id(i int) (string, bool) {
	if i < 0 || i >= len(r.ids) || r.ids[i] == "" {
		return "", false
	}
	return r.ids[i], true
}

// relative joins target onto the file's folder. A leading slash means the import root. Paths
// that climb out of the root resolve to nothing.
func (r *planResolver) relative(target string) (string, bool) {
	base := r.dir
	if strings.HasPrefix(target, "/") {
		base, target = "", strings.TrimLeft(target, "/")
	}
	full := path.Clean(join(base, target))
	if full == "." || full == ".." || strings.HasPrefix(full, "../") {
		return "", false
	}
	return full, true
}

func (r *planResolver) Note(target string, wiki bool) (string, bool) {
	if wiki {
		return r.wikiNote(target)
	}
	full, ok := r.relative(target)
	if !ok {
		return "", false
	}
	// A Notion database link names its CSV; the database is planned as a page of the same name.
	if strings.HasSuffix(full, ".csv") {
		full = strings.TrimSuffix(strings.TrimSuffix(full, ".csv"), "_all") + ".md"
	}
	for _, c := range []string{full, full + ".md"} {
		if i, ok := r.p.noteByPath[c]; ok {
			return r.id(i)
		}
	}
	for _, c := range []string{full, full + ".md"} {
		if hits := r.p.noteFold[fold(c)]; len(hits) == 1 {
			return r.id(hits[0])
		}
	}
	return "", false
}

func (r *planResolver) wikiNote(target string) (string, bool) {
	name := strings.TrimSuffix(strings.TrimSuffix(strings.Trim(target, "/"), ".md"), ".markdown")
	if name == "" {
		return "", false
	}
	var hits []int
	for i, it := range r.p.Items {
		key := it.Path
		if it.Source != "" {
			key = it.Source
		}
		key = strings.TrimSuffix(strings.TrimSuffix(key, ".md"), ".markdown")
		if strings.Contains(name, "/") {
			if fold(key) == fold(name) || strings.HasSuffix(fold(key), "/"+fold(name)) {
				hits = append(hits, i)
			}
		} else if fold(path.Base(key)) == fold(name) || (it.Folder && fold(it.Name) == fold(name)) {
			hits = append(hits, i)
		}
	}
	return r.pick(hits, func(i int) string { return r.p.Items[i].Path })
}

// pick chooses among several candidates the way Obsidian does: a unique match wins, then one
// in the same folder, then a single shortest path. Anything still ambiguous stays unresolved.
func (r *planResolver) pick(hits []int, pathOf func(int) string) (string, bool) {
	switch len(hits) {
	case 0:
		return "", false
	case 1:
		return r.id(hits[0])
	}
	var same []int
	for _, i := range hits {
		if parentDir(pathOf(i)) == r.dir {
			same = append(same, i)
		}
	}
	if len(same) == 1 {
		return r.id(same[0])
	}
	sort.SliceStable(hits, func(a, b int) bool { return len(pathOf(hits[a])) < len(pathOf(hits[b])) })
	if len(pathOf(hits[0])) < len(pathOf(hits[1])) {
		return r.id(hits[0])
	}
	return "", false
}

// Asset returns the archive path of the file a target names. Relative paths resolve from the
// file's folder; a bare name also matches a unique file anywhere (the Obsidian vault rule).
func (r *planResolver) Asset(target string) (string, bool) {
	if full, ok := r.relative(target); ok {
		if r.p.assetSet[full] {
			return full, true
		}
		if hits := r.p.assetFold[fold(full)]; len(hits) == 1 {
			return hits[0], true
		}
	}
	name := strings.Trim(target, "/")
	if name == "" {
		return "", false
	}
	var hits []string
	for _, a := range r.p.Assets {
		if strings.Contains(name, "/") {
			if fold(a) == fold(name) || strings.HasSuffix(fold(a), "/"+fold(name)) {
				hits = append(hits, a)
			}
		} else if fold(path.Base(a)) == fold(name) {
			hits = append(hits, a)
		}
	}
	switch len(hits) {
	case 0:
		return "", false
	case 1:
		return hits[0], true
	}
	sort.SliceStable(hits, func(a, b int) bool { return len(hits[a]) < len(hits[b]) })
	for _, h := range hits {
		if parentDir(h) == r.dir {
			return h, true
		}
	}
	if len(hits[0]) < len(hits[1]) {
		return hits[0], true
	}
	return "", false
}
