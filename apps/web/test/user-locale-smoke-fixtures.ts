export const userLocaleSmokePaths = {
  public: [
    (locale: string) => `/${locale}`,
    (locale: string) => `/${locale}/pricing`,
    (locale: string) => `/${locale}/blog/launch`,
    (locale: string) => `/${locale}/login`,
    (locale: string) => `/${locale}/register?token=invite-1`,
    (locale: string) => `/${locale}/magic-link`,
  ],
  app: (locale: string) => `/${locale}/app`,
} as const
