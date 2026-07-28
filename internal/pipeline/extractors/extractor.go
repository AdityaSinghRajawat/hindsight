package extractors

import (
	"github.com/hindsight-app/hindsight/internal/helpers"
	"github.com/hindsight-app/hindsight/internal/models"
)

func (registry *Registry) Register(routingKey string, extractor Extractor) {
	registry.extractorsByRoutingKey[routingKey] = extractor
}

// ExtractorForMime routes a MIME type to its extractor via helpers.ClassifyMime.
// A false return means no extractor is available and the caller must fall back
// to filename-only indexing.
func (registry *Registry) ExtractorForMime(mimeType string) (Extractor, models.FileTypeCategory, bool) {
	category, routingKey := helpers.ClassifyMime(mimeType)
	if routingKey == helpers.RoutingKeyNone {
		return nil, category, false
	}
	extractor, exists := registry.extractorsByRoutingKey[routingKey]
	if !exists || extractor == nil {
		return nil, category, false
	}
	return extractor, category, true
}
