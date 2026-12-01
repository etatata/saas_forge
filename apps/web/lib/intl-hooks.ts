import { useTranslations as useNextTranslations } from "next-intl"

export function useTranslations(namespace: string) {
  try {
    return useNextTranslations(namespace)
  } catch {
    return (key: string) => key
  }
}

export const useSafeTranslations = useTranslations
