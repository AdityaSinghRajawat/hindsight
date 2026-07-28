package customtypes

import (
	"github.com/hindsight-app/hindsight/internal/models"
	"github.com/hindsight-app/hindsight/internal/utils"
)

type FolderStatus struct {
	FolderID      int64  `json:"folderId"`
	Path          string `json:"path"`
	Enabled       bool   `json:"enabled"`
	FileCount     int    `json:"fileCount"`
	LastScannedAt *int64 `json:"lastScannedAt"`
}

// ToFolderStatusResponses maps watched folders and their file counts into the
// per-folder status views returned by index.listFolders and system.status.
func ToFolderStatusResponses(folders []models.Folder, counts map[int64]int) []FolderStatus {
	statuses := make([]FolderStatus, len(folders))
	for index, folder := range folders {
		statuses[index] = FolderStatus{
			FolderID:      folder.ID,
			Path:          folder.Path,
			Enabled:       folder.Enabled,
			FileCount:     counts[folder.ID],
			LastScannedAt: utils.TimePointerToMillis(folder.LastScannedAt),
		}
	}
	return statuses
}

type SystemStatus struct {
	FilesIndexed    int            `json:"filesIndexed"`
	FilesPending    int            `json:"filesPending"`
	FilesFailed     int            `json:"filesFailed"`
	Folders         []FolderStatus `json:"folders"`
	QueueDepth      int            `json:"queueDepth"`
	Workers         int            `json:"workers"`
	UptimeSeconds   int64          `json:"uptimeSec"`
	MemoryMegabytes int64          `json:"memMb"`
}
