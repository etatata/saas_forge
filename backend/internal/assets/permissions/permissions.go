// Package permissions declares the fixed capabilities owned by this domain.
package permissions

const (
	ContentRead      = "content.read"
	ContentConfigure = "content.configure"
	ContentPublish   = "content.publish"
)

func All() []string { return []string{ContentRead, ContentConfigure, ContentPublish} }
