import { announceSessionChange } from './session-events.ts'
import { AuthError } from './auth.ts'
import type { CreativeInputSummary } from './creative-inputs.ts'

export function notifyCreativeSessionLoss(error: unknown) {
  if (error instanceof AuthError && error.code === 'UNAUTHENTICATED') announceSessionChange('merchant')
}

export function creativeAccessLost(error: unknown) {
  return error instanceof AuthError && ['UNAUTHENTICATED', 'FORBIDDEN', 'NOT_FOUND'].includes(error.code)
}

export function creativeError(error: unknown, subject: string, action: string) {
  if (error instanceof AuthError) {
    if (error.code === 'MEMBER_FEE_LIMIT') return '本次报价超出你的费用上限，请工作空间所有者或管理员确认。'
    if (error.code === 'UNAUTHENTICATED') { notifyCreativeSessionLoss(error); return '登录已失效，请重新登录后读取。' }
    if (error.code === 'FORBIDDEN' || error.code === 'NOT_FOUND') return `${subject}不存在或当前已无权访问，请返回仍可访问的列表。`
    if (error.code === 'CONFLICT') return `${subject}已发生变化；未保存输入仍保留，请读取并比较服务器版本。`
    if (error.code === 'INVALID_INPUT') return `${subject}的输入未通过检查，请核对文字、时段及精确引用后再保存。`
    if (error.code === 'LICENSE_BLOCKED') return `${subject}的引用许可尚未通过或已失效，请核对用途、地域和有效期。`
    if (error.code === 'MARKETING_PREVIEW_NOT_READY') return '原任务当前无法确认制作，请核对阶段产出或到期任务。'
  }
  return `${subject}${action}失败，请稍后重试。`
}

export function creativeIssueText(issue: CreativeInputSummary['issues'][number], summary: CreativeInputSummary) {
  switch (issue.code) {
    case 'prompt_required': return '创作描述为空，请填写视频内容。'
    case 'skill_unavailable': return '所选技能暂不可用，请重新选择已开放技能。'
    case 'production_profile_unavailable': return '所选制作规范不可用，请重新核对当前技能。'
    case 'attachment_not_ready': {
      const index = summary.attachments.findIndex(item => item.id === issue.referenceId)
      return `附件${index >= 0 ? ` ${index + 1}` : ''}尚未就绪，请在素材中检查上传与验证状态。`
    }
    case 'reference_unavailable': {
      const index = summary.mentions.findIndex(item => item.id === issue.referenceId)
      return `资料引用${index >= 0 ? ` ${index + 1}` : ''}不可用，请移除或重新选择可访问的精确版本。`
    }
    default: return '当前输入尚未通过核对，请重新读取摘要并检查候选资料。'
  }
}
