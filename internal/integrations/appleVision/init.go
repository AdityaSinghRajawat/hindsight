//go:build darwin && cgo

package applevision

type VisionClient struct{}

func NewVisionClient() (*VisionClient, error) {
	return &VisionClient{}, nil
}
