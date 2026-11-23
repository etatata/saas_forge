package workflow

type TaskProductionScope struct {
	WorkspaceID, ProjectID, TaskID, RunID, RootJobID, Kind string
}

type TaskProductionSpecification struct {
	StoryboardRevision string `json:"storyboardRevision"`
	DurationMS         string `json:"durationMs"`
	AspectRatio        string `json:"aspectRatio"`
	Resolution         string `json:"resolution"`
}
