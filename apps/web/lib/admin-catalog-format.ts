/** Unit costs arrive as decimal yuan amounts and can be smaller than one fen. */
export function formatCatalogCny(value: string | number, locale: string) {
  return new Intl.NumberFormat(locale, {
    style: "currency",
    currency: "CNY",
    maximumFractionDigits: 20,
  }).format(value as number | Intl.StringNumericLiteral)
}

export function formatCredits(value: string, locale: string) {
  return new Intl.NumberFormat(locale).format(BigInt(value))
}
