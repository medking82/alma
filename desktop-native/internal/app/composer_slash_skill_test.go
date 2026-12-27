package app

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// Codex advertises skills as $name commands without an input hint.
// Picking one should leave room for instructions, even mid-draft.
func TestCmpSlashACPSkill(t *testing.T) {
	for _, tc := range []struct {
		name, behavior, command, hint string
		head, tail, draft, sent       string // | marks a caret before existing text
	}{
		{"default", "", "$design-system", "", "/$de", "", "/$design-system ", ""},
		{"second skill", "insert", "$review", "", "/$design /$re", "", "/$design /$review ", ""},
		{"at caret", "insert", "$review", "", "请 /$re", " 这段代码", "请 /$review |这段代码", ""},
		{"unknown setting", "other", "$review", "", "/$re", "", "/$review ", ""},
		{"immediate", "send", "$review", "", "check /$re", " this", "", "check /$review this"},
		{"takes input", "send", "$review", "file", "/$re", "", "/$review ", ""},
		{"ordinary command", "insert", "status", "", "/st", "", "", "/status"},
		{"command with input", "insert", "review", "file", "/re", "", "/review ", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := New()
			if tc.behavior != "" {
				a.settingsTree = map[string]any{"chat": map[string]any{"slashSkillBehavior": tc.behavior}}
			}
			it := cmpSlashItem{kind: cmpSlashACP, name: tc.command, hint: tc.hint}
			var sent string
			got, at := a.cmpSlashPick("", it, tc.head+tc.tail, utf8.RuneCountInString(tc.head), func(s string) bool {
				sent += s
				return true
			})
			before, after, _ := strings.Cut(tc.draft, "|")
			if got != before+after || at != utf8.RuneCountInString(before) || sent != tc.sent {
				t.Fatalf("draft %q at %d, sent %q, want %q and %q", got, at, sent, tc.draft, tc.sent)
			}
		})
	}
}

// Pick one skill with Enter and one with the mouse. Only the final Enter
// should submit the completed message, here to a running chat's queue.
func TestCmpSlashSkillDraft(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
	t.Setenv("ALMA_DATA_DIR", t.TempDir())
	a, ts, _ := queueApp(t)
	ts.data.Model, a.threads[0].Model = a.defaultModel, a.defaultModel
	a.cmp.models = []api.CmpModel{{ProviderID: "p", ProviderType: "acp", ID: "m", Name: "M"}}
	a.tk.acp = map[string]*tkACPList{"t1\x00p": {cmds: []api.TkACPCommand{{Name: "$design"}, {Name: "$review"}}}}
	tt := ui.NewTester(a.View, 1100, 760)
	step := func() {
		for range 4 {
			tt.Advance(50 * time.Millisecond)
			tt.Frame()
		}
	}
	step()
	tt.Type("/$de")
	step()
	a.client = api.NewClient("") // enable submission to the local queue
	a.cmp.listsAt, a.tk.plugAt = time.Now(), time.Now()
	tt.Key(0, ui.KeyEnter)
	step()
	if got := a.draft["t1"]; got != "/$design " || len(a.cmp.queue["t1"]) != 0 {
		t.Fatalf("first Enter left %q and queued %q", got, queuedTexts(a))
	}
	tt.Type("/$re")
	step()
	if err := tt.Click("/$review"); err != nil {
		t.Fatal(err)
	}
	step()
	tt.Type("check spacing")
	step()
	const want = "/$design /$review check spacing"
	if got := a.draft["t1"]; got != want || len(a.cmp.queue["t1"]) != 0 {
		t.Fatalf("after typing: %q, queued %q", got, queuedTexts(a))
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := queuedTexts(a); got != want || a.draft["t1"] != "" {
		t.Fatalf("queued %q, draft %q", got, a.draft["t1"])
	}
}

func TestSettingsSlashSkillBehavior(t *testing.T) {
	sh := newSettingsHarness(t, "chat", 740)
	sh.frames(4)
	const path = "chat.slashSkillBehavior"
	hits := sh.a.settingsSearch("slash skill")
	if len(hits) == 0 || hits[0].tab != "chat" || hits[0].anchor != a2ChatRadioID[path] {
		t.Fatalf("no Chat setting for slash skills: %v", hits)
	}
	sh.a.settingsJump(hits[0])
	sh.frames(4)
	sh.click(t, "Insert into draft")
	sh.frames(4)
	sh.click(t, "Send immediately")
	sh.waitPut(t, 1)
	sh.frames(5)
	if sh.a.settingAt(path) != "send" || !sh.tt.HasText("Send immediately") {
		t.Fatalf("after selection: %v", sh.a.settingAt(path))
	}
	sh.a.restoreDefaults("chat")
	sh.waitPut(t, 2)
	sh.frames(5)
	if sh.a.settingAt(path) != "insert" || !sh.tt.HasText("Insert into draft") {
		t.Fatalf("after restoring defaults: %v", sh.a.settingAt(path))
	}
	sh.mu.Lock()
	defer sh.mu.Unlock()
	for i, want := range []string{"send", "insert"} {
		chat, _ := sh.puts[i]["chat"].(map[string]any)
		if chat["slashSkillBehavior"] != want {
			t.Fatalf("save %d: got %v, want %s", i+1, chat, want)
		}
	}
}
