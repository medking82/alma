package app

import (
	"encoding/json"
	"slices"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// Ultracode is a Claude session setting paired with xhigh, not an ACP effort value.
func cmpSupportsUltracode(m *api.CmpModel) bool {
	return m != nil && m.ProviderType == "acp" && m.Capabilities.AcpUltracode &&
		slices.Contains(m.Capabilities.AcpEffortLevels, "xhigh") && slices.Contains(cmpAllowedEfforts(m), "xhigh")
}

func (a *App) cmpUltracodeModel(key string) string {
	if model, ok := a.cmp.ultracode[key]; ok {
		return model
	}
	var meta struct {
		Model string `json:"claudeUltracodeModel"`
	}
	if d := a.cmpThreadData(key); d != nil {
		_ = json.Unmarshal(d.Metadata, &meta)
	}
	return meta.Model
}

func (a *App) cmpUltracode(key string, m *api.CmpModel) bool {
	return cmpSupportsUltracode(m) && a.cmpUltracodeModel(key) == m.Key() && a.cmpEffort(key, m) == "xhigh"
}

func cmpUltracodePatch(patch map[string]any, model string) {
	meta, _ := patch["metadata"].(map[string]any)
	if meta == nil {
		meta = map[string]any{}
		patch["metadata"] = meta
	}
	meta["claudeUltracodeModel"] = model
}
