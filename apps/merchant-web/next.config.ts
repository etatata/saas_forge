import type { NextConfig } from "next"
import { apiRewrites } from "./lib/api-proxy.ts"

// Origins and upstreams must match at build and runtime.
const rewrites = apiRewrites(process.env)
const nextConfig: NextConfig = {
 async rewrites() { return rewrites },
 async headers() { return [{ source: "/:path*", headers: [{ key: "Referrer-Policy", value: "no-referrer" }, { key: "Cache-Control", value: "no-store" }] }] },
}
export default nextConfig
