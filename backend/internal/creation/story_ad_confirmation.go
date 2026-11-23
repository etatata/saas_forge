package creation

import (
	"strings"

	"dianying.local/backend/internal/identity"
)

// ValidateStoryAdConfirmation validates the content facts required before a
// story advertisement can enter production. The caller supplies the latest
// license decision for each exact character version referenced by the frozen
// storyboard. It does not create a production authorization or perform a
// license lookup itself.
func ValidateStoryAdConfirmation(content StoryboardContent, licensedCharacterVersions map[string]bool) error {
	if _, err := ValidateStoryboardContent(content); err != nil {
		return err
	}
	if len(content.Characters) == 0 {
		return identity.ErrInvalid
	}
	for _, character := range content.Characters {
		if !licensedCharacterVersions[character.VersionID] {
			return identity.ErrForbidden
		}
	}
	for _, shot := range content.Shots {
		if strings.TrimSpace(shot.Dialogue) == "" {
			return identity.ErrInvalid
		}
	}
	return nil
}
