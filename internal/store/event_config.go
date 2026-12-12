package store

func WithEventDependencyEvidence[P any](config Config[P]) Config[P] {
	config.EventDependencyEvidence = true
	return config
}
