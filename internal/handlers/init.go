package handlers

import "github.com/hindsight-app/hindsight/internal/services"

type SystemHandler struct {
	version      string
	indexService *services.IndexService
	shutdownFunc func()
}

func NewSystemHandler(
	version string,
	indexService *services.IndexService,
	shutdownFunc func(),
) *SystemHandler {
	return &SystemHandler{version: version, indexService: indexService, shutdownFunc: shutdownFunc}
}

type IndexHandler struct {
	indexService *services.IndexService
}

func NewIndexHandler(indexService *services.IndexService) *IndexHandler {
	return &IndexHandler{indexService: indexService}
}

type SearchHandler struct {
	searchService *services.SearchService
}

func NewSearchHandler(searchService *services.SearchService) *SearchHandler {
	return &SearchHandler{searchService: searchService}
}

type FilesHandler struct {
	fileService *services.FileService
}

func NewFilesHandler(fileService *services.FileService) *FilesHandler {
	return &FilesHandler{fileService: fileService}
}
