const retiredSections = ["creative", "projects", "assets", "works"]

export function isRetiredMerchantPath(path: string) {
  const match = /^\/w\/[^/]+(?:\/([^/?#]+))?/.exec(path)
  return !!match?.[1] && retiredSections.includes(match[1])
}
