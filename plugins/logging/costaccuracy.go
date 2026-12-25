package logging

import (
	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/logstore"
	"github.com/pin-gou/celer-route/framework/modelcatalog/datasheet"
)

// usageHasProviderTokens reports whether a usage payload carries token counts
// or usage details that could only have come from a provider response. A bare
// Cost-only usage object (e.g. the streaming fallback placeholder) is not
// provider-reported usage for accuracy purposes.
func usageHasProviderTokens(usage *schemas.BifrostLLMUsage) bool {
	if usage == nil {
		return false
	}
	if usage.PromptTokens > 0 || usage.CompletionTokens > 0 || usage.TotalTokens > 0 {
		return true
	}
	if usage.PromptTokensDetails != nil &&
		(usage.PromptTokensDetails.CachedReadTokens > 0 ||
			usage.PromptTokensDetails.CachedWriteTokens > 0 ||
			usage.PromptTokensDetails.CachedWriteTokenDetails != nil) {
		return true
	}
	if usage.CompletionTokensDetails != nil &&
		(usage.CompletionTokensDetails.ReasoningTokens > 0 || usage.CompletionTokensDetails.AudioTokens > 0) {
		return true
	}
	return false
}

// entryHasGatewayEstimatedTokens reports whether the entry carries token
// counters without a provider usage payload. Those counters are the gateway's
// own reconstruction (e.g. partial stream/failure estimates) and map to the
// gateway_estimated band.
func entryHasGatewayEstimatedTokens(entry *logstore.Log) bool {
	if entry == nil || entry.TokenUsageParsed != nil {
		return false
	}
	return entry.PromptTokens > 0 ||
		entry.CompletionTokens > 0 ||
		entry.TotalTokens > 0 ||
		entry.CachedReadTokens > 0
}

// classifyLogCostAccuracy derives logs.cost_accuracy for a completed log row.
// Legacy rows written before this classification existed keep the database
// default ('unknown') and are intentionally not backfilled.
func classifyLogCostAccuracy(entry *logstore.Log) string {
	if entry == nil {
		return datasheet.CostAccuracyUnknown
	}
	hasProviderUsage := usageHasProviderTokens(entry.TokenUsageParsed)
	hasEstimatedTokens := !hasProviderUsage && entryHasGatewayEstimatedTokens(entry)
	return datasheet.ClassifyCostAccuracy(hasProviderUsage, hasEstimatedTokens)
}

// classifyUpdateCostAccuracy derives logs.cost_accuracy for the update path.
func classifyUpdateCostAccuracy(data *UpdateLogData) string {
	if data == nil {
		return datasheet.CostAccuracyUnknown
	}
	hasProviderUsage := usageHasProviderTokens(data.TokenUsage)
	hasEstimatedTokens := !hasProviderUsage && data.HasEstimatedTokens
	return datasheet.ClassifyCostAccuracy(hasProviderUsage, hasEstimatedTokens)
}
