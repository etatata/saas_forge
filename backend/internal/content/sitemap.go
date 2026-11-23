package content

import "sort"

func Sitemap(entries []Entry) []string {
	public := Public(entries)
	urls := make([]string, 0, len(public))
	for _, entry := range public {
		urls = append(urls, "/"+entry.Locale+"/pages/"+entry.Slug)
	}
	sort.Strings(urls)
	return urls
}
