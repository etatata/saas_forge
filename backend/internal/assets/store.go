package assets

import (
	"dianying.local/backend/internal/filevault"
	"regexp"
)

type LocalStore = filevault.LocalStore
type CloudStore = filevault.CloudStore

var NewLocalStore = filevault.NewLocalStore
var NewCloudStore = filevault.NewCloudStore
var objectKey = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
