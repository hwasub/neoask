package safety

type SafetyRegistryOptions struct {
	Engine SafetyEngine
}

func CreateSafetyEngine(opts SafetyRegistryOptions) SafetyEngine {
	if opts.Engine != nil {
		return opts.Engine
	}
	return NewNativeSafetyEngine()
}
