package importer

import (
	"strings"
	"testing"

	"github.com/grejojoby/mindmax/internal/attachments"
	"github.com/grejojoby/mindmax/internal/identity"
)

func TestNotionImportIntegration(t *testing.T) {
	ctx, pool := disposableDB(t)
	owner := identity.Principal{UserID: "user0", WorkspaceID: "workspace0"}
	files, err := attachments.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer files.Close()
	im := &Importer{Pool: pool, Attachments: attachments.New(pool, files)}

	const home, tasks, plan, ship = "11111111111111111111111111111111", "22222222222222222222222222222222", "33333333333333333333333333333333", "44444444444444444444444444444444"
	enc := func(s string) string { return strings.ReplaceAll(s, " ", "%20") }
	export := map[string]string{
		"Export/Home " + home + ".md":                                       "# Home\n\nSee [Tasks](" + enc("Home "+home+"/Tasks "+tasks+".csv") + ") and [Plan](" + enc("Home "+home+"/Plan "+plan+".md") + ").\n\n![pic](" + enc("Home "+home+"/pic.png") + ")\n",
		"Export/Home " + home + "/Plan " + plan + ".md":                     "# Plan\n\nStatus: Draft\n\nBack to [Home](" + enc("../Home "+home+".md") + ")\n",
		"Export/Home " + home + "/Tasks " + tasks + ".csv":                  "\xef\xbb\xbfName,Status\nShip,Done\n",
		"Export/Home " + home + "/Tasks " + tasks + "_all.csv":              "\xef\xbb\xbfName,Status\nShip,Done\n",
		"Export/Home " + home + "/Tasks " + tasks + "/Ship " + ship + ".md": "# Ship\n\nStatus: Done\n",
		"Export/Home " + home + "/pic.png":                                  png,
	}
	run := func(id string) *Report {
		t.Helper()
		rep, err := im.Run(ctx, owner, id, "notion.zip", zipOf(t, export))
		if err != nil || rep.State != "done" {
			t.Fatalf("notion import %+v %v", rep, err)
		}
		return rep
	}
	rep := run("55555555-5555-4555-8555-555555555555")
	if rep.Notes != 4 || len(rep.SourceMap) != 4 || rep.Counts["database-as-table"] != 1 || rep.Counts["already-imported"] != 0 {
		t.Fatalf("report %+v", rep)
	}
	var kind string
	_ = pool.QueryRow(ctx, `SELECT kind FROM public.mindmax_imports WHERE id='55555555-5555-4555-8555-555555555555'`).Scan(&kind)
	if kind != "notion" {
		t.Fatalf("kind %q", kind)
	}
	title := func(id string) (string, string, string) {
		var tt, parent, content string
		if err := pool.QueryRow(ctx, `SELECT n.title, coalesce(p.title,''), n.content::text FROM public.mindmax_notes n LEFT JOIN public.mindmax_notes p ON p.id=n.parent_id WHERE n.id=$1`, id).Scan(&tt, &parent, &content); err != nil {
			t.Fatal(err)
		}
		return tt, parent, content
	}
	for pid, want := range map[string][2]string{home: {"Home", ""}, plan: {"Plan", "Home"}, tasks: {"Tasks", "Home"}, ship: {"Ship", "Tasks"}} {
		tt, parent, _ := title(rep.SourceMap[pid])
		if tt != want[0] || parent != want[1] {
			t.Fatalf("page %s: %q under %q, want %q under %q", pid, tt, parent, want[0], want[1])
		}
	}
	_, _, homeDoc := title(rep.SourceMap[home])
	if !strings.Contains(homeDoc, "#note="+rep.SourceMap[tasks]) || !strings.Contains(homeDoc, "#note="+rep.SourceMap[plan]) {
		t.Fatalf("Home links must point at the Tasks database and Plan notes: %s", homeDoc)
	}
	_, _, tasksDoc := title(rep.SourceMap[tasks])
	if !strings.Contains(tasksDoc, `"type": "table"`) && !strings.Contains(tasksDoc, `"type":"table"`) || !strings.Contains(tasksDoc, "Ship") {
		t.Fatalf("the database must become a table: %s", tasksDoc)
	}
	var attached int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM public.mindmax_attachments WHERE note_id IN ($1,$2)`, rep.SourceMap[home], rep.SourceMap[tasks]).Scan(&attached)
	if attached != 2 {
		t.Fatalf("the image and the database CSV must be attached: %d", attached)
	}

	// A second import of the same export is flagged page by page; rolling it back leaves the first.
	again := run("66666666-6666-4666-8666-666666666666")
	if again.Counts["already-imported"] != 4 || again.NeedsReview < 4 {
		t.Fatalf("duplicate import report %+v", again)
	}
	if _, err := im.Rollback(ctx, owner, "66666666-6666-4666-8666-666666666666"); err != nil {
		t.Fatal(err)
	}
	var live int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM public.mindmax_notes WHERE owner_id='user0' AND deleted_at IS NULL AND title IN ('Home','Plan','Tasks','Ship')`).Scan(&live)
	if live != 4 {
		t.Fatalf("rollback must trash only the second copy: %d live", live)
	}
}
