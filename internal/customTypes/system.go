package customtypes

import (
	"fmt"

	"github.com/go-playground/validator/v10"
)

type SystemPingParams struct{}

func (params *SystemPingParams) Validate() error {
	validate := validator.New()
	if err := validate.Struct(params); err != nil {
		return fmt.Errorf("validation failed: %w", err)
	}
	return nil
}

type SystemPing struct {
	Pong    bool   `json:"pong"`
	Version string `json:"version"`
}

type SystemStatusParams struct{}

func (params *SystemStatusParams) Validate() error {
	validate := validator.New()
	if err := validate.Struct(params); err != nil {
		return fmt.Errorf("validation failed: %w", err)
	}
	return nil
}

type SystemShutdownParams struct{}

func (params *SystemShutdownParams) Validate() error {
	validate := validator.New()
	if err := validate.Struct(params); err != nil {
		return fmt.Errorf("validation failed: %w", err)
	}
	return nil
}

type SystemShutdown struct {
	Stopping bool `json:"stopping"`
}
