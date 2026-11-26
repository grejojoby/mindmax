package notion

import (
	"strings"
	"testing"
)

const id = "0123456789abcdef0123456789abcdef"

func TestNames(t *testing.T) {
	if CleanName("Roadmap "+id+".md") != "Roadmap.md" || CleanName("Roadmap "+id) != "Roadmap" || CleanName("plain.md") != "plain.md" {
		t.Fatal("CleanName")
	}
	if PageID("a/Tasks "+id+"_all.csv") != id || PageID("x.md") != "" {
		t.Fatal("PageID")
	}
	if !Detect([]string{"Home " + id + ".md", "Home " + id + "/a.png"}) || Detect([]string{"a.md", "b.md", "c " + id + ".md"}) {
		t.Fatal("Detect")
	}
}

func TestPrepareAddsDatabasePages(t *testing.T) {
	paths := []string{"Home " + id + ".md", "Home " + id + "/Tasks " + id + ".csv", "Home " + id + "/Tasks " + id + "_all.csv", "Home " + id + "/Tasks " + id + "/Row " + id + ".md", "Solo " + id + "_all.csv"}
	out, csvFor := Prepare(paths)
	if len(out) != len(paths)+2 || csvFor["Home "+id+"/Tasks "+id+".md"] != "Home "+id+"/Tasks "+id+".csv" || csvFor["Solo "+id+".md"] != "Solo "+id+"_all.csv" {
		t.Fatalf("%v %v", out, csvFor)
	}
}

func TestCSVMarkdown(t *testing.T) {
	md, cut, ok := CSVMarkdown("Tasks", []byte("\xef\xbb\xbfName,Status\nShip | it,Done\n\"Multi\nline\",\n"))
	want := "# Tasks\n\n| Name | Status |\n| --- | --- |\n| Ship \\| it | Done |\n| Multi line |   |\n"
	if !ok || cut || md != want {
		t.Fatalf("%q", md)
	}
	wide := strings.Repeat("c,", 9) + "c\n"
	if _, cut, ok := CSVMarkdown("W", []byte(wide)); !ok || !cut {
		t.Fatal("more than 8 columns must be cut and reported")
	}
}
