package assets

import (
	"dianying.local/backend/internal/filevault"
	"regexp"
)

type DockerValidator = filevault.DockerValidator

var imageID = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
