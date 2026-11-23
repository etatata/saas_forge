package facts

import "time"

type WorkMaterial struct {
	ID            string    `json:"id"`
	ProjectID     string    `json:"projectId"`
	TaskID        string    `json:"taskId"`
	WorkVersionID string    `json:"workVersionId"`
	FileID        string    `json:"fileId"`
	FileVersionID string    `json:"fileVersionId"`
	SHA256        string    `json:"sha256"`
	CreatedAt     time.Time `json:"createdAt"`
}

type WorkMaterialPage struct {
	Items      []WorkMaterial `json:"items"`
	NextCursor *string        `json:"nextCursor"`
}
