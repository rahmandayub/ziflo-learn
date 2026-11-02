package gemini

// Key-tier detection for BYOK (Phase 4).
//
// On first use (session start) the backend checks whether the configured key
// tier can support the v2 enhancement pass. Some BYOK tiers are lower than
// the 67k default or lack access to the model in use; in that case the
// session auto-selects v1 (correction-only) and the caller tells the user why
// instead of silently failing per turn.
//
// This is a local heuristic, not a provider probe: it never spends quota. A
// live 401/404/429 still maps per turn via ClassifyProviderError.

import (
	"strings"
)

// TierDowngradeReason explains why v2 was disabled for this key.
type TierDowngradeReason string

const (
	TierOK                TierDowngradeReason = ""
	TierLowTPM            TierDowngradeReason = "low_tpm_ceiling"
	TierModelInaccessible TierDowngradeReason = "model_not_accessible"
)

// ShouldForceV1ForTier reports whether the configured tier cannot support v2.
// ceiling is the per-key TPM ceiling; model is the configured model string.
// Zero ceiling means "unset" (treat as the default, never force): tests and
// embedders construct Config{} directly while LoadConfig always fills the
// model. Only an explicitly low ceiling or an explicitly marked model forces.
func ShouldForceV1ForTier(ceiling int, model string) (bool, TierDowngradeReason) {
	if ceiling > 0 && ceiling < DefaultTPMCeiling/2 {
		return true, TierLowTPM
	}
	m := strings.ToLower(strings.TrimSpace(model))
	if m == "" {
		return false, TierOK
	}
	// Unknown/custom model names are allowed (BYOK may point at a new model),
	// but an explicit "unsupported" marker or empty string is not.
	if strings.Contains(m, "unsupported") || strings.Contains(m, "invalid") {
		return true, TierModelInaccessible
	}
	return false, TierOK
}
