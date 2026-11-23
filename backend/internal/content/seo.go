package content

type Entry struct {
	Slug      string
	Locale    string
	Title     string
	Status    string
	Canonical string
}

func Public(entries []Entry) []Entry {
	result := make([]Entry, 0, len(entries))
	for _, entry := range entries {
		if entry.Status == "published" {
			result = append(result, entry)
		}
	}
	return result
}
