package platform

// Cross-platform stubs: real per-OS power integrations arrive post-v1.
// They must stay conservative — reporting "not on battery" keeps the
// pipeline at full speed rather than silently throttling forever.

func IsOnBattery() bool { return false }

func IsUserActive() bool { return false }
