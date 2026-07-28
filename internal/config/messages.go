package config

// userFacingMessages holds reusable user-facing strings behind getters; handlers must not inline them.
type userFacingMessages struct {
	folderNotFound        string
	folderAlreadyAdded    string
	folderPathNotAbsolute string
	fileNotFound          string
	queryRequired         string
	queryTooLong          string
	invalidCursor         string
	indexUnavailable      string
	daemonNotRunning      string
	shutdownInitiated     string
	internalError         string
}

var messageRegistry = userFacingMessages{
	folderNotFound:        "folder does not exist",
	folderAlreadyAdded:    "folder is already being watched",
	folderPathNotAbsolute: "folder path must be absolute",
	fileNotFound:          "file not found",
	queryRequired:         "query must not be empty",
	queryTooLong:          "query exceeds the maximum allowed length",
	invalidCursor:         "cursor is not valid",
	indexUnavailable:      "the index is still opening; try again shortly",
	daemonNotRunning:      "the hindsight daemon is not running",
	shutdownInitiated:     "daemon shutdown initiated",
	internalError:         "an internal error occurred",
}

func GetMessageFolderNotFound() string { return messageRegistry.folderNotFound }

func GetMessageFolderAlreadyAdded() string { return messageRegistry.folderAlreadyAdded }

func GetMessageFolderPathNotAbsolute() string { return messageRegistry.folderPathNotAbsolute }

func GetMessageFileNotFound() string { return messageRegistry.fileNotFound }

func GetMessageQueryRequired() string { return messageRegistry.queryRequired }

func GetMessageQueryTooLong() string { return messageRegistry.queryTooLong }

func GetMessageInvalidCursor() string { return messageRegistry.invalidCursor }

func GetMessageIndexUnavailable() string { return messageRegistry.indexUnavailable }

func GetMessageDaemonNotRunning() string { return messageRegistry.daemonNotRunning }

func GetMessageShutdownInitiated() string { return messageRegistry.shutdownInitiated }

func GetMessageInternalError() string { return messageRegistry.internalError }
