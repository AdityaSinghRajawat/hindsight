package integrations

import (
	"context"
	"os/exec"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hindsight-app/hindsight/internal/integrations/poppler"
)

func TestPopplerExtractText(t *testing.T) {
	if _, err := exec.LookPath("pdftotext"); err != nil {
		t.Skip("pdftotext not installed on this machine")
	}
	client, err := poppler.NewPdfToTextClient()
	require.NoError(t, err)

	// The pure-Go-built fixture from the unit suite is also valid input here.
	pdfPath := writeFixturePDF(t, "Meridian Bank loan pre-approval letter")
	text, err := client.ExtractText(context.Background(), pdfPath)
	require.NoError(t, err)
	require.Contains(t, text, "pre-approval")
}

func TestPopplerConstructorFailsWithoutBinary(t *testing.T) {
	if _, err := exec.LookPath("pdftotext"); err == nil {
		t.Skip("pdftotext installed; the missing-binary path is not testable here")
	}
	_, err := poppler.NewPdfToTextClient()
	require.Error(t, err)
}
