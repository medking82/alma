package app

import (
	"crypto/sha256"
	"encoding/hex"
	"log"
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
}

// agRoleTextW is the least width a role's text, and its model field, keep
// beside their buttons; with less room the buttons go below.
const agRoleTextW = 160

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
		m, _ := in[d.id].(map[string]any)
		r := agRoleModel{model: agStr(m["model"], ""), on: agBool(m["enabled"], false)}
		r.provider, _ = m["provider"].(string)
		if r.model != "" {
			out[d.id] = r
		}
	}
	return out
}

// agSetRole writes one role and nothing else of settings.agents (agPatch sends
// only that). A cleared one is null, since the server merges.
func (a *App) agSetRole(id string, r agRoleModel) {
	var v any
	if r.model != "" {
		v = map[string]any{"model": r.model, "enabled": r.on, "provider": r.provider}
	}
	a.sw.set("agents.roleModels."+id, v)
}

// agLoadRoleModels asks for the models a role may be given: the enabled ones
// (the server refuses any other), and none of an ACP agent's, which brings its
// own tools and may run another model than the one picked.
func (a *App) agLoadRoleModels(st *agState) {
	if st.rolesAsked || a.client == nil {
		return
	}
	st.rolesAsked, st.rolesWait = true, true
	client := a.client
	go func() {
		provs, err := client.CHProviders(a.ctx)
		if err != nil {
			log.Printf("settings: role models: %v", err)
		}
		var opts []chModelOpt
		for _, pr := range provs {
			if pr.Type == "acp" || !pr.Ready() {
				continue
			}
			digest := agProviderDigest(pr)
			for _, m := range pr.CHEnabledModels() {
				opts = append(opts, chModelOpt{value: pr.ID + ":" + m.ID, label: agOr(m.Name, m.ID), modelID: m.ID, providerID: pr.ID, providerName: pr.Name,
					reasoning: m.Capabilities.Reasoning, levels: m.Capabilities.ReasoningLevels, digest: digest})
			}
		}
		a.update(func() { st.roleModels, st.rolesWait = opts, false })
	}()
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
		return agRoleBlocked, T("settings.agents.roles.agentsOff", "Enable managed agents and sub-agents first.")
	case id == "advise" && pr != nil:
		return agRoleBlocked, T("settings.agents.roles.idTaken", "A custom agent already uses the id independent-advisor.")
	case id != "advise" && (pr == nil || !pr.enabled):
		return agRoleBlocked, T("settings.agents.roles.agentPaused", "Enable this agent in the crew roster first.")
	case loading:
		return agRoleLoading, ""
	case picked == nil:
		return agRoleBlocked, T("settings.agents.roles.missing", "This model is unavailable. Choose another model or turn off this role.")
	case picked.digest != r.provider:
		return agRoleChanged, T("settings.agents.roles.changed", "Provider settings changed. Check and confirm the model again.")
	}
	return agRoleActive, ""
}

// agRoles is the card: a row per role with its reset and switch, its model below
// (beside them a 600-wide window squeezes the text).
func (a *App) agRoles(c *ui.Context, p *theme.Palette, st *agState, o agSettings) {
	T := i18n.T
	a.agLoadRoleModels(st)
	a2Mark(c, p, "settings-agents-roles", sgRowsCard(c, p, func() {
		sH3(c, p, T("settings.agents.roles.title", "Role models"), 0)
		sDesc(c, p, T("settings.agents.roles.desc", "Each enabled role uses only the model you choose. Calls may incur charges. ACP agents are not supported."), 0)
	}, func() {
		for _, d := range agRoleDefs {
			a.agRoleRow(c.Key(d.id), p, st, o, d.id, d.agent,
				T("settings.agents.roles."+d.id+".title", d.title), T("settings.agents.roles."+d.id+".desc", d.desc))
		}
	}))
}

func (a *App) agRoleRow(c *ui.Context, p *theme.Palette, st *agState, o agSettings, id, agent, title, desc string) {
	T := i18n.T
	models := st.roleModels
	r := o.roles[id]
	var picked *chModelOpt
	for i := range models {
		if r.model != "" && models[i].value == r.model {
			picked = &models[i]
		}
	}
	state, why := o.agRoleStatus(id, agent, picked, st.rolesWait)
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
		a.agSetRole(id, next)
	}
	spec := sRowSpec{textW: agRoleTextW, title: title, desc: desc, alert: why, control: func() {
		box := ui.Box(c)
		if r.model == "" {
			box.Opacity(0.5)
		}
		box.Children(func() {
			if sSwitch(c, p, title, r.on) && r.model != "" {
				r.on = !r.on
				a.agSetRole(id, r)
			}
		})
	}, below: func() {
		ui.Row(c).Wrap().Gap(sgIconX).AlignItems(ui.Center).Children(func() {
			trig := agModelTrigger(c, p, title+": "+display, display).Grow(1).Shrink(1).Basis(agRoleTextW).MinWidth(0).MaxWidth(320).Disabled(st.rolesWait && len(models) == 0)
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
		spec.reset = func() { a.agSetRole(id, agRoleModel{}) }
	}
	switch state {
	case agRoleActive:
		spec.badge = func() { sBadge(c, p, T("settings.agents.roles.active", "In use"), p.Foreground, p.Muted) }
	case agRoleBlocked, agRoleChanged:
		spec.badge = func() {
			sBadge(c, p, T("settings.agents.roles.blocked", "Unavailable"), p.Destructive, p.Destructive.Alpha(0.1))
		}
	}
	sRowOf(c, p, spec)
}
