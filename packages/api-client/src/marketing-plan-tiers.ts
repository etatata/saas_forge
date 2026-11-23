import type { TierRelease } from './tier-pricing.ts'

const stages = {
 script: { capability: 'script.generate', units: ['request', 'call', 'unit'] },
 keyframe: { capability: 'image.generate', units: ['image', 'request', 'call', 'unit'] },
 video: { capability: 'video.image_to_video', units: ['second', 'shot', 'request', 'call', 'unit'] },
 voice: { capability: 'speech.synthesize', units: ['character', 'second', 'request', 'call', 'unit'] },
} as const
export type MarketingPlanStage = keyof typeof stages

// The draft head can contain different edits; choices use its published version.
export function marketingPlanTierOptions(stage: MarketingPlanStage, declared: string[], items: TierRelease[]): TierRelease[] {
 const rule = stages[stage]
 if (!declared.includes(rule.capability)) return []
 const published = items.flatMap(item => item.published ? [item.published] : item.state === 'published' ? [item] : [])
 return published.filter(item => item.state === 'published' && item.draft.capabilityCode === rule.capability && (rule.units as readonly string[]).includes(item.draft.unit))
}
