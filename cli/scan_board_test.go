package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

const testBoard = `# Board

| Project | Move | Do next | Notes live in | Next / pending | Touched |
|---|---|---|---|---|---|
| app (web) | Sam, REVIEW B | Pick a **colour** | CLAUDE.md | Live. Next: pick a colour. | 12-01 |
| vault | Sam, REVIEW C, private | Sort the papers | secret/place | Secret text. | 12-02 |
| tool | Claude | Fix the a \| b parser | CLAUDE.md | Next: fix it. | 12-20 |
| game | Try | Play it | CLAUDE.md | Live. | 12-20 |
| old | None | | CLAUDE.md | Live. Nothing pending. | 12-20 |

Some text.

| Not | A board |
|---|---|
| x | y |

| Thing | Where | Next / pending |
|---|---|---|
| Garden | notes/ | **Waiting on Sam:** seeds. Next: Order the seeds. Then dig. |
| Attic | notes/ | Next: clear it out. |
`

const testReview = `# Review

## A. Phone plan (yes/no)

- **Status:** cheaper plan found.
- **Decision:** switch to the [cheap one](x.md)?

## B. App colour (5 min)

- **What:** blue or green.

## C. Papers (two things due by Dec 31)

- Private detail.

## Done, for reference

Nothing here is an entry.
`

func testCards(t *testing.T) map[string]BoardCard {
	t.Helper()
	now := time.Date(2026, 12, 23, 15, 0, 0, 0, time.Local)
	projects := []Project{{Name: "app", Remote: "me/app", ChangeCount: 2, LastCommit: time.Date(2026, 12, 15, 1, 0, 0, 0, time.Local).Format(time.RFC3339)},
		{Name: "tool", LastCommit: time.Date(2026, 12, 23, 1, 0, 0, 0, time.Local).Format(time.RFC3339)}}
	pulls := map[string][]BoardPull{"me/app": {{Number: 7, Title: "Blue"}}}
	cards := boardCards(parseBoard(testBoard), parseReview(testReview), projects, pulls, now)
	var order []string
	out := map[string]BoardCard{}
	for _, c := range cards {
		order = append(order, c.Title)
		out[c.Title] = c
	}
	// Waiting follows the review file's order, then the board's
	want := []string{"Phone plan", "app", "vault", "Garden", "tool", "Attic", "game", "old"}
	if len(order) != len(want) {
		t.Fatalf("cards = %q", order)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("order = %q, want %q", order, want)
		}
	}
	return out
}

func TestBoardCards(t *testing.T) {
	cards := testCards(t)
	app := cards["app"]
	if app.Group != groupWaiting || app.Action != "Pick a colour" || app.Touched != "2026-12-01" || app.NotesBehind != 14 {
		t.Fatalf("app = %#v", app)
	}
	if app.Ask == nil || app.Ask.Text != "5 min" || app.Review == nil || app.Review.Title != "App colour" || app.Review.Body == "" {
		t.Fatalf("app review = %#v %#v", app.Ask, app.Review)
	}
	if app.Project == nil || app.Project.ChangeCount != 2 || len(app.Project.Pulls) != 1 {
		t.Fatalf("app project = %#v", app.Project)
	}
	if tool := cards["tool"]; tool.Action != "Fix the a | b parser" || tool.NotesBehind != 0 {
		t.Fatalf("tool = %#v", tool)
	}
	if cards["old"].Group != groupQuiet || cards["game"].Group != groupTry {
		t.Fatal("old should be quiet and game should be try")
	}
	if g := cards["Garden"]; g.Group != groupWaiting || g.Action != "Order the seeds" {
		t.Fatalf("a row with no Move or Do next = %#v", g)
	}
	if p := cards["Phone plan"]; p.Action != "Switch to the cheap one?" || p.Ask.Kind != "yesno" {
		t.Fatalf("an entry with no row = %#v", p)
	}
}

func TestBoardPrivate(t *testing.T) {
	v := testCards(t)["vault"]
	if !v.Private || v.Next != "" || v.Notes != "" || v.Review == nil || v.Review.Body != "" {
		t.Fatalf("private details left the server: %#v %#v", v, v.Review)
	}
	if v.Action != "Sort the papers" || v.Ask == nil || v.Ask.Text != "Due Dec 31" {
		t.Fatalf("vault = %#v", v)
	}
}

func TestParseAsk(t *testing.T) {
	for in, want := range map[string]string{
		"on or after 2027-01-02": "From Jan 2", "15 min": "15 min", "send it, try it (5 min": "5 min",
		"quick yes/no": "Yes or no", "by Dec 31": "Due Dec 31", "keep or delete": "", "when ready": "", "by May": "",
	} {
		got := ""
		if a := parseAsk(in); a != nil {
			got = a.Text
		}
		if got != want {
			t.Errorf("parseAsk(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTouchedDate(t *testing.T) {
	now := time.Date(2027, 1, 5, 9, 0, 0, 0, time.Local)
	for in, want := range map[string]string{"12-21": "2026-12-21", "01-05": "2027-01-05", "2026-03-01": "2026-03-01"} {
		if got, ok := touchedDate(in, now); !ok || got.Format("2006-01-02") != want {
			t.Errorf("touchedDate(%q) = %v", in, got)
		}
	}
	if _, ok := touchedDate("soon", now); ok {
		t.Error("read a date from text")
	}
}

func TestParsePulls(t *testing.T) {
	got, err := parsePulls([]byte(`[{"number":3,"title":"Fix","url":"https://x","repository":{"name":"app","nameWithOwner":"me/app"}}]`))
	if err != nil || len(got["me/app"]) != 1 || got["me/app"][0].Number != 3 || got["me/app"][0].Title != "Fix" {
		t.Fatalf("pulls = %#v, %v", got, err)
	}
}

func TestBuildBoardReport(t *testing.T) {
	dir := t.TempDir()
	if rep := buildBoardReport(dir, nil); rep.Configured || len(rep.Errors) != 0 {
		t.Fatalf("no config = %#v", rep)
	}
	write := func(name, text string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write("projects-config.json", `{"roots":["`+t.TempDir()+`"]}`)
	board := write("BOARD.md", testBoard)
	write("board-config.json", `{"board":"`+board+`","review":"`+filepath.Join(dir, "missing.md")+`"}`)
	rep := buildBoardReport(dir, nil)
	if !rep.Configured || len(rep.Cards) != 7 || len(rep.Errors) != 1 {
		t.Fatalf("report = %#v", rep)
	}
}
