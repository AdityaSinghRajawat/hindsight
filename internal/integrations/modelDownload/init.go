package modeldownload

import "github.com/hindsight-app/hindsight/internal/config"

type ModelDownloader struct {
	configuration *config.Config
}

func NewModelDownloader(configuration *config.Config) *ModelDownloader {
	return &ModelDownloader{configuration: configuration}
}
