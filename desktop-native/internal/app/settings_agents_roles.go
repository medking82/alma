package app

import (
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// Role models: a model of its own for five kinds of work, each with its own
// switch. While one is on the server runs that agent on exactly this model or
// refuses the task (electron/tools/roleModels.ts); this card says beforehand
// which of the two it will be.

// agRoleModel is ManagedAgentRoleModel (shared/lib/managedAgents.ts).
type agRoleModel struct {
	model, provider string // provider: agProviderDigest when it was confirmed
	on              bool
	cleared         bool // removed here: saved as null, since the server merges
}

const agAdvisorID = "independent-advisor"

// agRoleDefs is MANAGED_AGENT_ROLE_AGENTS with what the card says.
var agRoleDefs = []struct{ id, agent, title, desc string }{
	{"advise", agAdvisorID, "Independent advisor", "A second opinion with no tools. It sees only the question and the context sent with it."},
	{"research", "researcher", "Research", "Finding facts and comparing options. Used by Researcher."},
	{"implement", "developer", "Implementation", "Writing and changing code. Used by Developer."},
	{"analyze", "planner", "Analysis", "Breaking work down and planning it. Used by Planner."},
	{"review", "evaluator", "Review", "Checking finished work. Used by Evaluator."},
}

// agProviderDigest is roleProviderDigest (electron/tools/roleModels.ts):
// where a provider sends requests, without saving its address.
func agProviderDigest(pr api.CHProvider) string {
	base := strings.TrimRight(strings.TrimSpace(pr.BaseURL), "/")
	sum := sha256.Sum256([]byte(pr.Type + "\n" + base + "\n" + pr.APIFormat))
	return hex.EncodeToString(sum[:])
}

func agNormalizeRoles(v any) map[string]agRoleModel {
	in, _ := v.(map[string]any)
	out := map[string]agRoleModel{}
	for _, d := range agRoleDefs {
		raw, ok := in[d.id]
		if !ok {
			continue
		}
		m, _ := raw.(map[string]any)
		r := agRoleModel{model: agStr(m["model"], ""), on: agBool(m["enabled"], false)}
		r.provider, _ = m["provider"].(string)
		if r.model == "" {
			r = agRoleModel{cleared: true}
		}
		out[d.id] = r
	}
	return out
}

func agRolesJSON(roles map[string]agRoleModel) map[string]any {
	if len(roles) == 0 {
		return nil
	}
	out := map[string]any{}
	for id, r := range roles {
		if r.cleared {
			out[id] = nil
			continue
		}
		out[id] = map[string]any{"model": r.model, "enabled": r.on, "provider": r.provider}
	}
	return out
}

func (a *App) agSetRole(o agSettings, id string, r agRoleModel) {
	o.roles = maps.Clone(o.roles)
	o.roles[id] = r
	a.agCommit(o)
}

type agRoleState int

const (
	agRoleOff     agRoleState = iota // off, or no model yet
	agRoleLoading                    // on; the model list is on its way
	agRoleActive
	agRoleBlocked // on, and the server will refuse its tasks: see why
	agRoleChanged // the same, until the model is confirmed again
)

// agRoleStatus is what a Task to the role's agent meets now, and why when it
// would be refused.
func (o agSettings) agRoleStatus(id, agent string, picked *chModelOpt, loading bool) (agRoleState, string) {
	T := i18n.T
	r := o.roles[id]
	if r.model == "" || !r.on {
		return agRoleOff, ""
	}
	pr := o.byID(agent)
	switch {
	case !o.enabled || !o.subagents:
		return agRoleBlocked, T("settings.agents.roles.agentsOff", "Agents are switched off, so its tasks are refused.")
	case id == "advise" && pr != nil:
		return agRoleBlocked, T("settings.agents.roles.idTaken", "One of your own agents uses the id independent-advisor. Rename or delete it to use the advisor.")
	case id != "advise" && (pr == nil || !pr.enabled):
		return agRoleBlocked, T("settings.agents.roles.agentPaused", "Its agent is paused in the crew roster, so its tasks are refused.")
	case loading:
		return agRoleLoading, ""
	case picked == nil:
		return agRoleBlocked, T("settings.agents.roles.missing", "This model can't be found right now, so its tasks are refused. Pick another model or switch this off.")
	case picked.digest != r.provider:
		return agRoleChanged, T("settings.agents.roles.changed", "This provider's address or type has changed. Its tasks are refused until you confirm the model again.")
	}
	return agRoleActive, ""
}

// agRoles is the card: a row per role with its reset and switch, its model below
// (beside them a 600-wide window squeezes the text).
func (a *App) agRoles(c *ui.Context, p *theme.Palette, st *agState, o agSettings) {
	T := i18n.T
	a.agLoadModels(st)
	// An ACP agent brings its own tools and may run another model than the
	// one picked, so the server refuses it for a role.
	var models []chModelOpt
	for _, m := range st.models {
		if !m.acp {
			models = append(models, m)
		}
	}
	a2Mark(c, p, "settings-agents-roles", sgRowsCard(c, p, func() {
		sH3(c, p, T("settings.agents.roles.title", "Role models"), 0)
		sDesc(c, p, T("settings.agents.roles.desc", "Give a kind of work its own model. While a switch is on, that agent runs on the model you picked or not at all: Alma never swaps in another one."), 0)
	}, func() {
		for _, d := range agRoleDefs {
			a.agRoleRow(c.Key(d.id), p, st, o, d.id, d.agent,
				T("settings.agents.roles."+d.id+".title", d.title), T("settings.agents.roles."+d.id+".desc", d.desc), models)
		}
	}))
}

func (a *App) agRoleRow(c *ui.Context, p *theme.Palette, st *agState, o agSettings, id, agent, title, desc string, models []chModelOpt) {
	T := i18n.T
	r := o.roles[id]
	var picked *chModelOpt
	for i := range models {
		if r.model != "" && models[i].value == r.model {
			picked = &models[i]
		}
	}
	state, why := o.agRoleStatus(id, agent, picked, st.loading)
	display := T("settings.agents.roles.choose", "Choose a model")
	if picked != nil {
		display = picked.label + " · " + picked.providerName
	} else if r.model != "" {
		display = r.model
	}
	choose := func(v string) {
		next := agRoleModel{model: v, on: r.on}
		for _, m := range models {
			if m.value == v {
				next.provider = m.digest
			}
		}
		a.agSetRole(o, id, next)
	}
	spec := sRowSpec{title: title, desc: desc, alert: why, control: func() {
		box := ui.Box(c)
		if r.model == "" {
			box.Opacity(0.5)
		}
		box.Children(func() {
			if sSwitch(c, p, title, r.on) && r.model != "" {
				r.on = !r.on
				a.agSetRole(o, id, r)
			}
		})
	}, below: func() {
		ui.Row(c).Gap(sgIconX).AlignItems(ui.Center).Children(func() {
			trig := agModelTrigger(c, p, title+": "+display, display).Grow(1).MinWidth(0).MaxWidth(320).Disabled(st.loading && len(models) == 0)
			if st.rolePicks == nil {
				st.rolePicks = map[string]*chModelPick{}
			}
			pk := st.rolePicks[id]
			if pk == nil {
				pk = &chModelPick{}
				st.rolePicks[id] = pk
			}
			if trig.Clicked() {
				pk.open = !pk.open
				if pk.open {
					pk.search, pk.hi, pk.focused = "", 0, false
				}
			}
			a.modelTip(c, p, trig, "agent-role-"+id, picked, pk.open) // model_tip.go
			a.chModelPopover(c, p, pk, trig, models, r.model, T("settings.agents.searchModels", "Search models..."), T("settings.agents.noModels", "No models found"), choose)
			if state == agRoleChanged && sButton(c.Key("confirm"), p, btnOutlineSm, T("settings.agents.roles.confirm", "Confirm model"), false).Shrink(0).Clicked() {
				choose(r.model)
			}
		})
	}}
	if r.model != "" {
		spec.reset = func() { a.agSetRole(o, id, agRoleModel{cleared: true}) }
	}
	switch state {
	case agRoleActive:
		spec.badge = func() { sBadge(c, p, T("settings.agents.roles.active", "In use"), p.Foreground, p.Muted) }
	case agRoleBlocked, agRoleChanged:
		spec.badge = func() {
			sBadge(c, p, T("settings.agents.roles.blocked", "Refusing tasks"), p.Destructive, p.Destructive.Alpha(0.1))
		}
	}
	sRowOf(c, p, spec)
}
