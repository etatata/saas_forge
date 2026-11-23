export const metadata = { title: "SaaSForge Admin" }

export default function AdminPage() {
  return <main className="mx-auto max-w-6xl px-6 py-16"><p className="text-sm font-medium text-primary">SaaSForge Admin</p><h1 className="mt-3 text-3xl font-semibold">运营控制台</h1><div className="mt-8 grid gap-4 sm:grid-cols-2 lg:grid-cols-4">{["AI 供应商", "能力与价格", "支付与退款", "内容与审计"].map((item) => <div key={item} className="rounded-xl border p-5"><h2 className="font-medium">{item}</h2><p className="mt-2 text-sm text-muted-foreground">独立 Admin API 权限控制</p></div>)}</div></main>
}
