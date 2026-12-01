import { DefaultWorkspaceSession } from "@/components/auth/default-workspace-context"

export default function UserLocaleLayout({ children }: Readonly<{ children: React.ReactNode }>) {
  return <DefaultWorkspaceSession>{children}</DefaultWorkspaceSession>
}
