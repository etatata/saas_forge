import { recoveryToken } from './action-recovery.ts'
import type { MarketingBudget, NarrationAlignmentCandidate, NarrationSentence, StoryboardAudio, StoryboardContent, StoryboardDocument, StoryboardProfileReference } from './storyboard-documents.ts'

type AudioAsset = {state: string; versionId: string; sha256: string | null; media: {kind: string} | null}
const sha256 = (value: unknown): value is string => typeof value === 'string' && /^[a-f0-9]{64}$/.test(value)
const uuid = (value: unknown): value is string => typeof value === 'string' && /^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/.test(value)
const record = (value: unknown): Record<string, unknown> | undefined => value !== null && typeof value === 'object' && !Array.isArray(value) ? value as Record<string, unknown> : undefined

export function exactAudioSource(asset: AudioAsset | undefined): Pick<StoryboardAudio, 'fileVersionId' | 'fileSha256'> | null {
  if (asset?.state !== 'ready' || asset.media?.kind !== 'audio' || !sha256(asset.sha256) || !uuid(asset.versionId)) return null
  return {fileVersionId: asset.versionId, fileSha256: asset.sha256}
}

export function frozenTimelineProfile(budget: MarketingBudget): (StoryboardProfileReference & {name: string}) | null {
  const scope = record(budget.sourceScope)
  const summary = record(scope?.summary)
  const source = record(summary?.productionProfile)
  const profile = record(source?.profile)
  if (scope?.kind !== 'marketing_total' || summary?.videoTaskId !== budget.videoTaskId || source?.compilerRule !== 'marketing-profile-v1' || !uuid(source.skillVersionId) || !sha256(source.digest) || typeof profile?.key !== 'string' || typeof profile.name !== 'string') return null
  return {skillVersionId: source.skillVersionId, digest: source.digest, profileKey: profile.key, name: profile.name}
}

export function hasPublishedMarketingPreview(budget: MarketingBudget): boolean {
  const summary = record(record(budget.sourceScope)?.summary)
  return typeof summary?.digest === "string" && summary.digest.length > 0
}

export function enableTimeline(content: StoryboardContent, profile: StoryboardProfileReference, assets: readonly AudioAsset[]): StoryboardContent | null {
  if (content.schemaVersion !== 1) return null
  const audioTracks: StoryboardAudio[] = []
  for (const track of content.audioTracks) {
    const source = exactAudioSource(assets.find(item => item.versionId === track.fileVersionId))
    if (!source) return null
    audioTracks.push({...track, ...source, role:'background_music', gainMilli:1000})
  }
  const {skillVersionId,profileKey,digest} = profile
  return {...content,schemaVersion:2,productionProfile:{skillVersionId,profileKey,digest},audioTracks,captionCues:[]}
}

export function narrationTranscript(content: StoryboardContent, track: StoryboardAudio): string {
  return content.shots.filter(shot => Number(shot.startMs) < Number(track.endMs) && Number(track.startMs) < Number(shot.endMs)).map(shot => shot.dialogue).join('')
}

export function sourceSentences(content: StoryboardContent, track: StoryboardAudio): NarrationSentence[] {
  const shift = Number(track.offsetMs) - Number(track.startMs)
  return (content.captionCues ?? []).filter(cue => cue.audioTrackId === track.id).map(cue => ({startMs:String(Number(cue.startMs)+shift),endMs:String(Number(cue.endMs)+shift),text:cue.text}))
}

export function editTimelineSources(before: StoryboardContent, next: StoryboardContent): StoryboardContent {
  if (next.schemaVersion !== 2 || before.schemaVersion !== 2 || JSON.stringify(before) === JSON.stringify(next)) return next
  const content = {...next}
  delete content.nativeVideoPlan
  delete content.captionAlignments
  const narration = new Map(next.audioTracks.filter(track => track.role === 'narration').map(track => [track.id,track]))
  const captionCues = (next.captionCues ?? []).filter(cue => {
    const track = narration.get(cue.audioTrackId)
    return track && Number(cue.startMs) >= Number(track.startMs) && Number(cue.endMs) <= Math.min(Number(track.endMs),Number(next.durationMs))
  })
  const captionAlignments = (before.captionAlignments ?? []).filter(fact => {
    const track = narration.get(fact.trackId)
    const old = before.audioTracks.find(item => item.id === fact.trackId)
    if (!track || !old || ['fileVersionId','fileSha256','startMs','endMs','offsetMs'].some(key => old[key as keyof StoryboardAudio] !== track[key as keyof StoryboardAudio])) return false
    if (narrationTranscript(before, old) !== narrationTranscript(next, track)) return false
    return JSON.stringify((before.captionCues ?? []).filter(cue => cue.audioTrackId === fact.trackId)) === JSON.stringify(captionCues.filter(cue => cue.audioTrackId === fact.trackId))
  })
  return {...content,captionCues,...(captionAlignments.length ? {captionAlignments} : {})}
}

export type NarrationRecoveryLocator = {documentId: string; sourceRevision: string; projectRevision: string; targetRevision: string; trackId: string; sourceDigest: string; candidateDigest: string}

export function narrationLocator(candidate: NarrationAlignmentCandidate): NarrationRecoveryLocator {
  const {documentId, sourceDigest, digest: candidateDigest, input} = candidate
  return {documentId,sourceDigest,candidateDigest,sourceRevision:input.expectedRevision,projectRevision:input.expectedProjectRevision,trackId:input.trackId,targetRevision:String(BigInt(input.expectedRevision)+BigInt(1))}
}

export function decodeNarrationLocator(value: unknown): NarrationRecoveryLocator | null {
  if (value === null) return null
  const locator = record(value)
  const {documentId,sourceRevision,projectRevision,targetRevision,trackId,sourceDigest,candidateDigest} = locator ?? {}
  if (!recoveryToken(documentId) || !recoveryToken(trackId) || !sha256(sourceDigest) || !sha256(candidateDigest) ||
      typeof sourceRevision !== 'string' || !/^[1-9][0-9]{0,18}$/.test(sourceRevision) ||
      typeof projectRevision !== 'string' || !/^(0|[1-9][0-9]{0,18})$/.test(projectRevision) ||
      targetRevision !== String(BigInt(sourceRevision)+BigInt(1))) throw new Error('invalid narration recovery locator')
  return {documentId,sourceRevision,projectRevision,targetRevision,trackId,sourceDigest,candidateDigest}
}

export function narrationRecoveryMatches(document: StoryboardDocument, locator: NarrationRecoveryLocator): boolean {
  return document.id === locator.documentId && document.revision === locator.targetRevision && document.projectRevision === locator.projectRevision &&
    (document.content.captionAlignments ?? []).some(fact => fact.trackId === locator.trackId && fact.sourceRevision === locator.sourceRevision && fact.sourceDigest === locator.sourceDigest && fact.candidateDigest === locator.candidateDigest)
}
