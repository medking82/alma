package app

import (
	"bytes"
	"encoding/json"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// roleProviders are a provider with three models enabled and a fourth only in
// its catalogue, and an ACP agent that is ready to use.
func roleProviders(w http.ResponseWriter, r *http.Request) bool {
	switch r.URL.Path {
	case "/api/providers":
		w.Write([]byte(`[{"id":"ex","name":"Example","type":"custom","baseURL":"https://example.test/v1/","apiFormat":"openai-chat","enabled":true,
                       "models":["small","large","vendor/tagged:free"],
                       "availableModels":[{"id":"small","name":"Small 1"},{"id":"large","name":"Large 2 with a rather long display name"},
                               {"id":"vendor/tagged:free","name":"Tagged 3"},{"id":"spare","name":"Catalogue only"}]},
                       {"id":"agy","name":"Antigravity","type":"acp","apiKey":"k","enabled":true,"models":["gem"],"availableModels":[{"id":"gem","name":"Gem"}]}]`))
	case "/api/providers/ex/models":
		w.Write([]byte(`{"models":[{"id":"small","name":"Small 1"},{"id":"large","name":"Large 2 with a rather long display name"}]}`))
	case "/api/providers/agy/models":
		w.Write([]byte(`{"models":[{"id":"gem","name":"Gem"}]}`))
	default:
		return false
	}
	return true
}

// roleDigest is the vector in electron/tools/taskResolve.test.ts.
const roleDigest = "11ec6b83789dd0b40d860f652f3c22449de50b6d1a4045d4d34c60d7019df4e3"

func (sh *settingsHarness) lastRoles() map[string]any {
	sh.mu.Lock()
	defer sh.mu.Unlock()
	ag, _ := sh.puts[len(sh.puts)-1]["agents"].(map[string]any)
	rm, _ := ag["roleModels"].(map[string]any)
	return rm
}

func TestSettingsAgentRolesData(t *testing.T) {
	if got := agProviderDigest(api.CHProvider{Type: "custom", BaseURL: " https://example.test/v1// ", APIFormat: "openai-chat"}); got != roleDigest {
		t.Errorf("digest %s", got)
	}
	if _, ok := agToJSON(agNormalize(map[string]any{}))["roleModels"]; ok {
		t.Error("untouched settings gained roleModels")
	}
	// Only what differs from the server's copy is sent, whose numbers are read
	// as float64. A cleared role goes as null: the server merges.
	tree := agToJSON(agNormalize(nil))
	tree["roleModels"] = map[string]any{
		"advise":   map[string]any{"model": "a:b", "enabled": true, "provider": "d"},
		"review":   map[string]any{"model": "a:c", "enabled": true, "provider": "d"},
		"research": nil,
	}
	raw, err := json.Marshal(map[string]any{"agents": tree})
	if err != nil {
		t.Fatal(err)
	}
	steps := func(n int) func(a *App) {
		return func(a *App) {
			o := agNormalize(a.sw.get("agents"))
			o.maxSteps = n
			a.agCommit(o)
		}
	}
	for _, tc := range []struct {
		name string
		edit func(a *App)
		want string
	}{
		{"same number", steps(agStepsDefault), `{}`},
		{"other number", steps(81), `{"subagentMaxSteps":81}`},
		{"role set", func(a *App) { a.agSetRole("implement", agRoleModel{model: "ex:t:free", provider: "d"}) }, `{"roleModels":{"implement":{"enabled":false,"model":"ex:t:free","provider":"d"}}}`},
		{"role cleared", func(a *App) { a.agSetRole("review", agRoleModel{}) }, `{"roleModels":{"review":null}}`},
		{"role cleared, then a number", func(a *App) { a.agSetRole("review", agRoleModel{}); steps(81)(a) }, `{"roleModels":{"review":null},"subagentMaxSteps":81}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var saved map[string]any
			if err := json.Unmarshal(raw, &saved); err != nil {
				t.Fatal(err)
			}
			a := &App{}
			a.sw.begin(saved)
			tc.edit(a)
			got, err := json.Marshal(agPatch(a.sw.local["agents"], a.sw.saved["agents"]))
			if err != nil || string(got) != tc.want {
				t.Errorf("patch %s (%v), want %s", got, err, tc.want)
			}
		})
	}
}

// Off by default and not switchable without a model; a pick, the switch and
// the reset each save what the server needs.
func TestSettingsAgentRoles(t *testing.T) {
	sh := newSettingsHarnessWith(t, "agents", 1400, roleProviders)
	sh.frames(30)
	if !sh.tt.HasText("Role models") || sh.tt.HasText("In use") {
		t.Fatalf("card: %q", sh.tt.Texts())
	}
	sh.clickSwitch(t, "Implementation")
	sh.frames(30)
	if n := sh.putCount(); n != 0 {
		t.Fatalf("a role without a model was switched: %d saves", n)
	}
	sh.click(t, "Implementation: Choose a model")
	sh.frames(20)
	if sh.tt.HasText("Gem") {
		t.Error("the picker offers an ACP agent, which every role refuses")
	}
	if sh.tt.HasText("Catalogue only") {
		t.Error("the picker offers a model that is not enabled, which every role refuses")
	}
	sh.click(t, "Small 1")
	sh.waitPut(t, 1)
	r, _ := sh.lastRoles()["implement"].(map[string]any)
	if r["model"] != "ex:small" || r["enabled"] != false || r["provider"] != roleDigest || len(sh.lastRoles()) != 1 {
		t.Fatalf("picked: %v", sh.lastRoles())
	}
	sh.frames(20)
	sh.clickSwitch(t, "Implementation")
	sh.waitPut(t, 2)
	if r, _ = sh.lastRoles()["implement"].(map[string]any); r["enabled"] != true {
		t.Fatalf("switched on: %v", sh.lastRoles())
	}
	sh.frames(20)
	if !sh.tt.HasText("In use") {
		t.Error("the role in use does not say so")
	}
	sh.click(t, "Reset to default")
	sh.waitPut(t, 3)
	if v, ok := sh.lastRoles()["implement"]; !ok || v != nil {
		t.Fatalf("cleared: %v", sh.lastRoles())
	}
	// A model id may hold a colon itself, and only the edited role is saved.
	sh.frames(20)
	sh.click(t, "Research: Choose a model")
	sh.frames(20)
	sh.click(t, "Tagged 3")
	sh.waitPut(t, 4)
	r, _ = sh.lastRoles()["research"].(map[string]any)
	if r["model"] != "ex:vendor/tagged:free" || r["provider"] != roleDigest || len(sh.lastRoles()) != 1 {
		t.Fatalf("picked by an id with a colon: %v", sh.lastRoles())
	}
}

// With no match, Down and Enter neither save nor close the picker, and the
// keys work again once the search has matches.
func TestSettingsAgentRolesPickerNoMatch(t *testing.T) {
	sh := newSettingsHarnessWith(t, "agents", 1400, roleProviders)
	sh.frames(30)
	sh.click(t, "Implementation: Choose a model")
	sh.frames(20)
	if !sh.tt.HasText("Small 1") {
		t.Fatalf("the picker did not open: %q", sh.tt.Texts())
	}
	sh.tt.Type("zzz")
	sh.frames(20)
	if !sh.tt.HasText("No models found") || sh.tt.HasText("Small 1") {
		t.Fatalf("the search still has matches: %q", sh.tt.Texts())
	}
	sh.tt.Key(0, ui.KeyDown)
	sh.frames(4)
	sh.tt.Key(0, ui.KeyEnter)
	sh.frames(200) // past the autosave delay and the closing animation
	if n := sh.putCount(); n != 0 {
		t.Fatalf("Enter without a match saved %d times", n)
	}
	if !sh.tt.HasText("No models found") {
		t.Fatalf("Enter without a match closed the picker: %q", sh.tt.Texts())
	}
	for range "zzz" {
		sh.tt.Key(0, ui.KeyBackspace)
	}
	sh.frames(20)
	if !sh.tt.HasText("Small 1") {
		t.Fatalf("the models did not come back: %q", sh.tt.Texts())
	}
	// The highlight is on the first model again, so Down moves to the second.
	sh.tt.Key(0, ui.KeyDown)
	sh.tt.Key(0, ui.KeyEnter)
	sh.waitPut(t, 1)
	if r, _ := sh.lastRoles()["implement"].(map[string]any); r["model"] != "ex:large" || r["provider"] != roleDigest || len(sh.lastRoles()) != 1 {
		t.Fatalf("picked with the keys: %v", sh.lastRoles())
	}
}

// A role that is on and would be refused says so, with the reason.
func TestSettingsAgentRolesRefusing(t *testing.T) {
	role := func(model, digest string) map[string]any {
		return map[string]any{"model": model, "enabled": true, "provider": digest}
	}
	for name, tc := range map[string]struct {
		agents map[string]any
		want   string
	}{
		"gone":    {map[string]any{"roleModels": map[string]any{"review": role("ex:gone", roleDigest)}}, "This model is unavailable"},
		"spare":   {map[string]any{"roleModels": map[string]any{"review": role("ex:spare", roleDigest)}}, "This model is unavailable"},
		"acp":     {map[string]any{"roleModels": map[string]any{"review": role("agy:gem", roleDigest)}}, "This model is unavailable"},
		"off":     {map[string]any{"enabled": false, "roleModels": map[string]any{"review": role("ex:small", roleDigest)}}, "Enable managed agents"},
		"paused":  {map[string]any{"profiles": []any{map[string]any{"id": "evaluator", "name": "E", "enabled": false}}, "roleModels": map[string]any{"review": role("ex:small", roleDigest)}}, "Enable this agent in the crew roster"},
		"taken":   {map[string]any{"profiles": []any{map[string]any{"id": agAdvisorID, "name": "Mine"}}, "roleModels": map[string]any{"advise": role("ex:small", roleDigest)}}, "uses the id independent-advisor"},
		"changed": {map[string]any{"roleModels": map[string]any{"review": role("ex:small", "old")}}, "Check and confirm the model again"},
	} {
		t.Run(name, func(t *testing.T) {
			sh := newSettingsHarnessWith(t, "agents", 1400, roleProviders)
			sh.a.sw.set("agents", tc.agents)
			sh.frames(40)
			if text := strings.Join(sh.tt.Texts(), "\n"); !strings.Contains(text, tc.want) || !sh.tt.HasText("Unavailable") || sh.tt.HasText("In use") {
				t.Fatalf("want %q in %q", tc.want, sh.tt.Texts())
			}
			if name != "changed" {
				return
			}
			n := sh.putCount()
			sh.click(t, "Confirm model")
			sh.waitPut(t, n+1)
			if r, _ := sh.lastRoles()["review"].(map[string]any); r["provider"] != roleDigest || r["enabled"] != true {
				t.Fatalf("confirmed: %v", r)
			}
			sh.frames(20)
			if !sh.tt.HasText("In use") {
				t.Error("still refusing after it was confirmed")
			}
		})
	}
}

// TestSettingsAgentRolesShots draws the card in its states, light and dark,
// narrow and wide, into $ALMA_SETTINGS_SHOTS when that is set.
func TestSettingsAgentRolesShots(t *testing.T) {
	dir := os.Getenv("ALMA_SETTINGS_SHOTS")
	if dir == "" {
		t.Skip("ALMA_SETTINGS_SHOTS is not set")
	}
	states := map[string]any{
		"advise":    map[string]any{"model": "ex:large", "enabled": true, "provider": roleDigest},
		"research":  map[string]any{"model": "ex:small", "enabled": false, "provider": roleDigest},
		"implement": map[string]any{"model": "ex:gone", "enabled": true, "provider": roleDigest},
		"review":    map[string]any{"model": "ex:small", "enabled": true, "provider": "old"},
	}
	shot := func(t *testing.T, name, lang, mode, size string, w int, roles any) {
		sh := newSettingsHarnessWith(t, "agents", 1000, roleProviders)
		sh.a.sw.set("general", map[string]any{"theme": mode, "language": lang})
		i18n.SetLanguage(lang)
		sh.a.themeSetting = mode
		sh.tt = ui.NewTester(sh.a.SettingsView, w, 1000)
		sh.tt.SetScale(2)
		sh.tt.SetDark(mode == "dark")
		if roles != nil {
			sh.a.sw.set("agents", map[string]any{"roleModels": roles})
		}
		sh.frames(20)
		if hits := sh.a.settingsSearch(i18n.T("settings.agents.roles.title", "")); len(hits) > 0 {
			sh.a.settingsJump(hits[0])
		}
		sh.frames(300) // past the jump's highlight
		if name == "picker" {
			sh.click(t, i18n.T("settings.agents.roles.analyze.title", "")+": "+i18n.T("settings.agents.roles.choose", ""))
			sh.frames(40)
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, sh.tt.Image()); err != nil {
			t.Fatal(err)
		}
		file := strings.Join([]string{"roles", name, lang, mode, size}, "-") + ".png"
		if err := os.WriteFile(filepath.Join(dir, file), buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, lang := range []string{"en", "zh"} {
		for _, mode := range []string{"light", "dark"} {
			t.Run(lang+"-"+mode, func(t *testing.T) {
				for size, w := range map[string]int{"narrow": 600, "default": 980, "wide": 1440} {
					shot(t, "default", lang, mode, size, w, nil)
					shot(t, "states", lang, mode, size, w, states)
				}
				shot(t, "picker", lang, mode, "default", 980, states)
			})
		}
	}
}
