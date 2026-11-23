import { siteJSON } from "./auth.ts"
import type { components } from "./schema.d.ts"

export type MarketingRequestInput = components["schemas"]["MarketingRequestInput"]
export type MarketingRequestReceipt = components["schemas"]["MarketingRequestReceipt"]
export const marketingRequestStatusLabels: Record<MarketingRequestReceipt["status"], string> = { awaiting_input: "等待补充输入", awaiting_confirmation: "等待确认", queued: "等待执行", running: "执行中", succeeded: "已完成", failed: "执行失败", canceled: "已取消", user_not_continued: "用户未继续" }

export async function submitMarketingRequest(workspaceId: string, projectId: string, input: MarketingRequestInput, key: string, signal?: AbortSignal): Promise<MarketingRequestReceipt> {
  return await siteJSON("merchant", `/api/v1/workspaces/${encodeURIComponent(workspaceId)}/projects/${encodeURIComponent(projectId)}/marketing-requests`, "POST", input, { "Idempotency-Key": key }, signal) as MarketingRequestReceipt
}
