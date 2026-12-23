package main

// Board: every project grouped by whose move is next, read from the user's own markdown notes
// (a board with one table row per project, and a list of decisions) plus the state of its repo.
// Read-only: the notes stay the only copy, and basecamp never writes to them.
//
// The files come from ~/.basecamp/board-config.json:
//
//	{ "board": "~/notes/BOARD.md", "review": "~/notes/REVIEW.md" }
//
// The board is every markdown table whose header has a Project (or Thing) column:
//
//	| Project | Move | Do next | Notes live in | Next / pending | Touched |
//	|---|---|---|---|---|---|
//	| app (web) | Me, REVIEW A | Pick a colour | CLAUDE.md | Live. Next: pick a colour. | 12-21 |
//
// Move says whose turn it is: Claude, Try (use it and report back), None, or anyone else's name
// for "waiting on you". "REVIEW A" links the row to that entry in the review file, and "private"
// keeps the row's and the entry's details out of the API, so only "Do next" is shown.
// Columns are found by name, so their order doesn't matter. Without a Move, the group is
// guessed from the Next / pending text.
//
// The review file has one "## A. Title (what's asked)" heading per decision, most urgent first.
// Entries that no row links to get a card of their own.

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type BoardConfig struct {
	Board  string `json:"board"`
	Review string `json:"review,omitempty"`
}

type BoardReport struct {
	GeneratedAt string      `json:"generatedAt"`
	ConfigPath  string      `json:"configPath"`
	Configured  bool        `json:"configured"`
	Cards       []BoardCard `json:"cards"`
	Errors      []string    `json:"errors,omitempty"`
}

// Groups, in the order the page shows them.
const (
	groupWaiting = "waiting"
	groupClaude  = "claude"
	groupTry     = "try"
	groupQuiet   = "quiet"
)

type BoardCard struct {
	ID          string        `json:"id"`
	Title       string        `json:"title"`
	Group       string        `json:"group"`
	Action      string        `json:"action,omitempty"`
	Touched     string        `json:"touched,omitempty"` // YYYY-MM-DD
	Ask         *BoardAsk     `json:"ask,omitempty"`
	Private     bool          `json:"private,omitempty"`
	Next        string        `json:"next,omitempty"`  // markdown
	Notes       string        `json:"notes,omitempty"` // markdown
	Review      *BoardReview  `json:"review,omitempty"`
	Project     *BoardProject `json:"project,omitempty"`
	NotesBehind int           `json:"notesBehind,omitempty"` // days the last commit is ahead of Touched

	order int
}

// BoardAsk is what a review heading says about time: "(5 min)", "(yes/no)", "(by Dec 31)".
type BoardAsk struct {
	Kind string `json:"kind"` // due, time, yesno
	Text string `json:"text"`
}

type BoardReview struct {
	Letter string `json:"letter"`
	Title  string `json:"title"`
	Body   string `json:"body,omitempty"` // markdown
}

type BoardProject struct {
	Name        string         `json:"name"`
	LastCommit  string         `json:"lastCommit,omitempty"`
	LastSubject string         `json:"lastSubject,omitempty"`
	ChangeCount int            `json:"changeCount"`
	Issues      []ProjectIssue `json:"issues,omitempty"`
	Pulls       []BoardPull    `json:"pulls,omitempty"`
}

type BoardPull struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	URL    string `json:"url"`
}

// notesBehindDays is how far a repo may run ahead of its board row before the card says so.
const notesBehindDays = 7

// ---------- Parsing ----------

type boardRow struct {
	name, move, doNext, notes, next, touched string
}

// tableCells splits a markdown table line on its pipes, leaving escaped ones (\|) alone.
func tableCells(line string) []string {
	s := strings.ReplaceAll(strings.TrimSpace(line), `\|`, "\x00")
	s = strings.TrimSuffix(strings.TrimPrefix(s, "|"), "|")
	parts := strings.Split(s, "|")
	for i := range parts {
		parts[i] = strings.TrimSpace(strings.ReplaceAll(parts[i], "\x00", "|"))
	}
	return parts
}

var tableRuleRe = regexp.MustCompile(`^\|[\s:|-]+$`)

func parseBoard(md string) []boardRow {
	columns := map[string]string{
		"project": "name", "thing": "name", "move": "move", "do next": "doNext",
		"notes live in": "notes", "where": "notes", "next / pending": "next", "loose ends": "next", "touched": "touched",
	}
	var rows []boardRow
	var cols []string // nil outside a board table
	inTable := false
	for _, line := range strings.Split(md, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "|") {
			inTable, cols = false, nil
			continue
		}
		cells := tableCells(line)
		if !inTable {
			inTable = true
			named := false
			for _, c := range cells {
				col := columns[strings.ToLower(c)]
				cols = append(cols, col)
				named = named || col == "name"
			}
			if !named {
				cols = nil
			}
			continue
		}
		if cols == nil || tableRuleRe.MatchString(strings.TrimSpace(line)) {
			continue
		}
		var r boardRow
		for i, c := range cells {
			if i >= len(cols) {
				break
			}
			switch cols[i] {
			case "name":
				r.name = c
			case "move":
				r.move = c
			case "doNext":
				r.doNext = c
			case "notes":
				r.notes = c
			case "next":
				r.next = c
			case "touched":
				r.touched = c
			}
		}
		if r.name != "" {
			rows = append(rows, r)
		}
	}
	return rows
}

type reviewEntry struct {
	letter, title, ask, body string
	first, last              int // line numbers, from 1
}

var (
	reviewHeadRe = regexp.MustCompile(`^## ([A-Z])\. (.+)$`)
	askRe        = regexp.MustCompile(`^(.*?)\s*\(([^()]+)\)$`)
)

func parseReview(md string) []reviewEntry {
	var out []reviewEntry
	open := false
	lines := strings.Split(md, "\n")
	for i, line := range lines {
		if m := reviewHeadRe.FindStringSubmatch(strings.TrimRight(line, " \r")); m != nil {
			e := reviewEntry{letter: m[1], title: m[2], first: i + 1, last: i + 1}
			if a := askRe.FindStringSubmatch(m[2]); a != nil {
				e.title, e.ask = a[1], a[2]
			}
			out = append(out, e)
			open = true
			continue
		}
		if strings.HasPrefix(line, "# ") || strings.HasPrefix(line, "## ") {
			open = false
		}
		if open {
			e := &out[len(out)-1]
			e.body += line + "\n"
			if strings.TrimSpace(line) != "" {
				e.last = i + 1
			}
		}
	}
	for i := range out {
		out[i].body = strings.TrimSpace(out[i].body)
	}
	return out
}

var (
	minutesRe = regexp.MustCompile(`(?i)\b(\d+) ?min\b`)
	yesNoRe   = regexp.MustCompile(`(?i)\byes(/| or )no\b`)
	dueRe     = regexp.MustCompile(`(?i)\b(by|due|after|from)\s+(\d{4}-\d{2}-\d{2}|(?:jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]* \d{1,2})\b`)
)

// parseAsk reads the bracketed end of a review heading. A date wins over a length of time.
func parseAsk(s string) *BoardAsk {
	if m := dueRe.FindStringSubmatch(s); m != nil {
		day := m[2]
		if t, err := time.Parse("2006-01-02", day); err == nil {
			day = t.Format("Jan 2")
		}
		word := "Due"
		if w := strings.ToLower(m[1]); w == "after" || w == "from" {
			word = "From"
		}
		return &BoardAsk{"due", word + " " + day}
	}
	if m := minutesRe.FindStringSubmatch(s); m != nil {
		return &BoardAsk{"time", m[1] + " min"}
	}
	if yesNoRe.MatchString(s) {
		return &BoardAsk{"yesno", "Yes or no"}
	}
	return nil
}

var (
	mdLinkRe    = regexp.MustCompile(`\[([^\]]+)\]\([^)]*\)`)
	bulletRe    = regexp.MustCompile(`^\s*(?:[-*]|\d+\.)\s+(.+)$`)
	boldLabelRe = regexp.MustCompile(`^\*\*[^*]+:\*\*\s*`)
	parensRe    = regexp.MustCompile(`\s*\([^()]*\)`)
	reviewRefRe = regexp.MustCompile(`\bREVIEW ([A-Z])\b`)
	privateRe   = regexp.MustCompile(`(?i)\bprivate\b`)
)

func plainText(s string) string {
	s = mdLinkRe.ReplaceAllString(s, "$1")
	return strings.TrimSpace(strings.NewReplacer("**", "", "`", "").Replace(s))
}

func upperFirst(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	return strings.ToUpper(string(r[0])) + string(r[1:])
}

// reviewAction is the one line for an entry with no board row: the bracketed ask, unless that
// only says when or how long, else its Decision, else its first bullet.
func reviewAction(e reviewEntry) string {
	if e.ask != "" && parseAsk(e.ask) == nil {
		return upperFirst(plainText(e.ask))
	}
	first, decision, inDecision := "", "", false
	for _, line := range strings.Split(e.body, "\n") {
		m := bulletRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		if strings.HasPrefix(m[1], "**Decision:**") {
			inDecision = true
		}
		text := plainText(boldLabelRe.ReplaceAllString(m[1], ""))
		if text == "" {
			continue
		}
		if first == "" {
			first = text
		}
		if inDecision {
			decision = text
			break
		}
	}
	if decision != "" {
		first = decision
	}
	return upperFirst(first)
}

// rowGroup reads the Move column, or guesses from the row's text when it's empty.
func rowGroup(r boardRow) string {
	move := strings.ToLower(parensRe.ReplaceAllString(r.move, ""))
	move, _, _ = strings.Cut(move, ",")
	switch strings.TrimSpace(move) {
	case "claude":
		return groupClaude
	case "try":
		return groupTry
	case "none", "-":
		return groupQuiet
	case "":
		text := strings.ToLower(r.next)
		switch {
		case strings.Contains(text, "waiting on"):
			return groupWaiting
		case text == "" || strings.Contains(text, "nothing pending"):
			return groupQuiet
		}
		return groupClaude
	}
	return groupWaiting
}

// rowAction is the Do next cell, or the sentence after "Next:" when a row has none yet.
func rowAction(r boardRow) string {
	if r.doNext != "" {
		return plainText(r.doNext)
	}
	text := plainText(r.next)
	if _, after, ok := strings.Cut(text, "Next: "); ok {
		text = after
	}
	if i := strings.Index(text, ". "); i > 0 {
		text = text[:i]
	}
	return upperFirst(strings.TrimSuffix(text, "."))
}

// touchedDate reads "12-21" as the latest December 21 that isn't in the future.
func touchedDate(s string, now time.Time) (time.Time, bool) {
	if t, err := time.ParseInLocation("2006-01-02", s, now.Location()); err == nil {
		return t, true
	}
	t, err := time.ParseInLocation("2006-01-02", fmt.Sprintf("%d-%s", now.Year(), s), now.Location())
	if err != nil {
		return time.Time{}, false
	}
	if t.After(now) {
		t = t.AddDate(-1, 0, 0)
	}
	return t, true
}

// ---------- Building ----------

func boardCards(rows []boardRow, entries []reviewEntry, projects []Project, pulls map[string][]BoardPull, now time.Time) []BoardCard {
	byLetter := map[string]int{}
	for i, e := range entries {
		byLetter[e.letter] = i
	}
	byName := map[string]Project{}
	for _, p := range projects {
		byName[strings.ToLower(p.Name)] = p
	}
	linked := map[string]bool{}
	cards := []BoardCard{}
	for i, r := range rows {
		title := plainText(parensRe.ReplaceAllString(r.name, ""))
		c := BoardCard{ID: "row-" + strconv.Itoa(i), Title: title, Group: rowGroup(r), Action: rowAction(r), order: len(entries) + i}
		c.Private = privateRe.MatchString(r.move)
		if !c.Private {
			c.Next, c.Notes = r.next, r.notes
		}
		touched, hasTouched := touchedDate(r.touched, now)
		if hasTouched {
			c.Touched = touched.Format("2006-01-02")
		}
		if m := reviewRefRe.FindStringSubmatch(r.move); m != nil {
			if n, ok := byLetter[m[1]]; ok {
				e := entries[n]
				linked[e.letter] = true
				c.order = n
				c.Ask = parseAsk(e.ask)
				c.Review = &BoardReview{Letter: e.letter, Title: e.title}
				if !c.Private {
					c.Review.Body = e.body
				}
			}
		}
		if p, ok := byName[strings.ToLower(title)]; ok {
			bp := &BoardProject{Name: p.Name, LastCommit: p.LastCommit, LastSubject: p.LastSubject, ChangeCount: p.ChangeCount, Issues: p.Issues}
			bp.Pulls = pulls[p.Remote]
			c.Project = bp
			if last, err := time.Parse(time.RFC3339, p.LastCommit); err == nil && hasTouched {
				l := last.In(now.Location())
				day := time.Date(l.Year(), l.Month(), l.Day(), 12, 0, 0, 0, now.Location())
				if n := int(day.Sub(touched).Hours() / 24); n >= notesBehindDays {
					c.NotesBehind = n
				}
			}
		}
		cards = append(cards, c)
	}
	for i, e := range entries {
		if linked[e.letter] {
			continue
		}
		cards = append(cards, BoardCard{ID: "review-" + e.letter, Title: plainText(e.title), Group: groupWaiting, Action: reviewAction(e),
			Ask: parseAsk(e.ask), Review: &BoardReview{Letter: e.letter, Title: e.title, Body: e.body}, order: i})
	}
	rank := map[string]int{groupWaiting: 0, groupClaude: 1, groupTry: 2, groupQuiet: 3}
	sort.SliceStable(cards, func(a, b int) bool {
		if rank[cards[a].Group] != rank[cards[b].Group] {
			return rank[cards[a].Group] < rank[cards[b].Group]
		}
		return cards[a].order < cards[b].order
	})
	return cards
}

// lastEdited is the day an entry's lines last changed, from git; "" when the file isn't in git.
// Lines not committed yet count as today.
func lastEdited(path string, e reviewEntry) string {
	var newest int64
	for _, l := range gitLines(filepath.Dir(path), "blame", "--porcelain", "-L", fmt.Sprintf("%d,%d", e.first, e.last), "--", filepath.Base(path)) {
		if v, ok := strings.CutPrefix(l, "committer-time "); ok {
			if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > newest {
				newest = n
			}
		}
	}
	if newest == 0 {
		return ""
	}
	return time.Unix(newest, 0).Format("2006-01-02")
}

func boardConfigPath(dataDir string) string {
	return filepath.Join(expandHome(dataDir), "board-config.json")
}

// buildBoardReport reads the notes and checks the repos. pulls may be nil.
func buildBoardReport(dataDir string, pulls func() (map[string][]BoardPull, error)) BoardReport {
	now := time.Now()
	rep := BoardReport{GeneratedAt: now.Format(time.RFC3339), ConfigPath: boardConfigPath(dataDir), Cards: []BoardCard{}}
	data, err := os.ReadFile(rep.ConfigPath)
	if errors.Is(err, fs.ErrNotExist) {
		return rep
	}
	var cfg BoardConfig
	if err == nil {
		err = json.Unmarshal(data, &cfg)
	}
	if err != nil {
		rep.Errors = append(rep.Errors, "board-config.json: "+err.Error())
		return rep
	}
	if cfg.Board == "" {
		return rep
	}
	rep.Configured = true

	board, err := os.ReadFile(expandHome(cfg.Board))
	if err != nil {
		rep.Errors = append(rep.Errors, cfg.Board+": "+describeReadErr(err))
	}
	var entries []reviewEntry
	if cfg.Review != "" {
		review, err := os.ReadFile(expandHome(cfg.Review))
		if err != nil {
			rep.Errors = append(rep.Errors, cfg.Review+": "+describeReadErr(err))
		}
		entries = parseReview(string(review))
	}

	var open map[string][]BoardPull
	var pullsErr error
	var wg sync.WaitGroup
	if pulls != nil {
		wg.Add(1)
		go func() { defer wg.Done(); open, pullsErr = pulls() }()
	}
	projects := buildProjectsReport(dataDir)
	wg.Wait()
	if pullsErr != nil {
		rep.Errors = append(rep.Errors, "Open pull requests: "+pullsErr.Error())
	}

	rep.Cards = boardCards(parseBoard(string(board)), entries, projects.Projects, open, now)
	for i := range rep.Cards {
		c := &rep.Cards[i]
		if c.Touched != "" || c.Review == nil {
			continue
		}
		for _, e := range entries {
			if e.letter == c.Review.Letter {
				c.Touched = lastEdited(expandHome(cfg.Review), e)
			}
		}
	}
	return rep
}

// ---------- Open pull requests ----------

// pullCache keeps the last answer from GitHub for a few minutes, so opening the page doesn't
// wait on the network each time. This is the one thing on the page that isn't read offline.
type pullCache struct {
	mu    sync.Mutex
	at    time.Time
	pulls map[string][]BoardPull
}

const pullCacheFor = 5 * time.Minute

func (c *pullCache) get() (map[string][]BoardPull, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Since(c.at) < pullCacheFor {
		return c.pulls, nil
	}
	if !commandExists("gh") {
		return nil, nil
	}
	pulls, err := openPulls()
	if err != nil {
		return c.pulls, err // the last good answer, if any
	}
	c.at, c.pulls = time.Now(), pulls
	return pulls, nil
}

// openPulls lists the signed-in user's open pull requests by owner/repo.
func openPulls() (map[string][]BoardPull, error) {
	out, err := runOutput("gh", "search", "prs", "--state", "open", "--author", "@me", "--limit", "100", "--json", "repository,number,title,url")
	if err != nil {
		return nil, errors.New("GitHub didn't answer (run gh auth status to check the sign-in)")
	}
	return parsePulls([]byte(out))
}

func parsePulls(data []byte) (map[string][]BoardPull, error) {
	var list []struct {
		BoardPull
		Repository struct {
			NameWithOwner string `json:"nameWithOwner"`
		} `json:"repository"`
	}
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, err
	}
	pulls := map[string][]BoardPull{}
	for _, p := range list {
		pulls[p.Repository.NameWithOwner] = append(pulls[p.Repository.NameWithOwner], p.BoardPull)
	}
	return pulls, nil
}

func registerBoardRoutes(mux *http.ServeMux, dataDir string) {
	var mu sync.Mutex
	cache := &pullCache{}
	mux.HandleFunc("GET /api/board", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		rep := buildBoardReport(dataDir, cache.get)
		mu.Unlock()
		dotWriteJSON(w, http.StatusOK, rep)
	})
}

func runBoard(args []string) {
	fs := flag.NewFlagSet("board", flag.ExitOnError)
	pretty := fs.Bool("pretty", false, "Pretty-print JSON")
	data := fs.String("data", defaultDataDir(), "Directory holding board-config.json")
	fs.Parse(args)
	enc := json.NewEncoder(os.Stdout)
	if *pretty {
		enc.SetIndent("", "  ")
	}
	enc.Encode(buildBoardReport(*data, (&pullCache{}).get))
}
