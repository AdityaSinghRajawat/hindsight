package modeldownload

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/hindsight-app/hindsight/internal/config"
	"github.com/hindsight-app/hindsight/internal/utils"
)

// This file is the ONLY place in the codebase where HTTP requests execute —
// the optional first-run model download from pinned, checksummed URLs. It
// honors HINDSIGHT_DISABLE_NETWORK absolutely.

type modelArtifact struct {
	url            string
	checksumSHA256 string
	targetPath     string
}

// EnsureModelFiles verifies (and if permitted, downloads) the embedding model
// and its tokenizer vocabulary. With the network disabled and files missing it
// returns an error and the daemon runs BM25-only.
func (modelDownloader *ModelDownloader) EnsureModelFiles(ctx context.Context) error {
	artifacts := []modelArtifact{
		{
			url:            config.GetModelDownloadURL(),
			checksumSHA256: config.GetModelChecksumSHA256(),
			targetPath:     modelDownloader.configuration.ModelPath(),
		},
		{
			url:            config.GetVocabularyDownloadURL(),
			checksumSHA256: config.GetVocabularyChecksumSHA256(),
			targetPath:     modelDownloader.configuration.VocabularyPath(),
		},
	}

	for _, artifact := range artifacts {
		verified, err := fileMatchesChecksum(artifact.targetPath, artifact.checksumSHA256)
		if err != nil {
			return err
		}
		if verified {
			continue
		}
		if modelDownloader.configuration.NetworkDisabled() {
			return fmt.Errorf(
				"model file %s is missing and HINDSIGHT_DISABLE_NETWORK forbids downloading it",
				artifact.targetPath,
			)
		}
		if err := modelDownloader.download(ctx, artifact); err != nil {
			return err
		}
	}
	return nil
}

func fileMatchesChecksum(path string, expectedChecksum string) (bool, error) {
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("open %s for checksum: %w", path, err)
	}
	defer file.Close()
	hasher := sha256.New()
	if _, err := io.Copy(hasher, file); err != nil {
		return false, fmt.Errorf("hash %s: %w", path, err)
	}
	return hex.EncodeToString(hasher.Sum(nil)) == expectedChecksum, nil
}

func (modelDownloader *ModelDownloader) download(
	ctx context.Context,
	artifact modelArtifact,
) error {
	startTime := time.Now()
	defer utils.LogInfoWithTimeTaken(ctx, "model download", startTime)

	request, err := utils.NewGetRequest(ctx, artifact.url)
	if err != nil {
		return err
	}
	client := &http.Client{}
	response, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("download %s: %w", artifact.url, err)
	}
	defer response.Body.Close()
	if err := utils.EnsureSuccessStatus(response); err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(artifact.targetPath), 0700); err != nil {
		return fmt.Errorf("create model directory: %w", err)
	}
	temporary, err := os.CreateTemp(filepath.Dir(artifact.targetPath), "download-*")
	if err != nil {
		return fmt.Errorf("create temporary download file: %w", err)
	}
	defer os.Remove(temporary.Name())

	hasher := sha256.New()
	if _, err := io.Copy(io.MultiWriter(temporary, hasher), response.Body); err != nil {
		temporary.Close()
		return fmt.Errorf("write download %s: %w", artifact.targetPath, err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("close download %s: %w", artifact.targetPath, err)
	}

	actualChecksum := hex.EncodeToString(hasher.Sum(nil))
	if actualChecksum != artifact.checksumSHA256 {
		return fmt.Errorf("checksum mismatch for %s: expected %s, got %s — refusing the file",
			artifact.url, artifact.checksumSHA256, actualChecksum)
	}
	if err := os.Chmod(temporary.Name(), 0600); err != nil {
		return fmt.Errorf("restrict download permissions: %w", err)
	}
	if err := os.Rename(temporary.Name(), artifact.targetPath); err != nil {
		return fmt.Errorf("move download into place %s: %w", artifact.targetPath, err)
	}
	return nil
}
