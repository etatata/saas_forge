import type { Character } from '../../../../packages/api-client/src/characters'
import type { StoryboardContent } from '../../../../packages/api-client/src/storyboard-documents'

type CharacterReference = StoryboardContent['characters'][number]
export type StoryboardCharacterChoice = {
  id: string
  selected: boolean
  versionId: string
  currentVersionId: string | null
  label: string
}

export function storyboardCharacterChoices(available: Character[], selected: CharacterReference[]): StoryboardCharacterChoice[] {
  const saved = new Map(selected.map(item => [item.id, item]))
  const choices: StoryboardCharacterChoice[] = available.map(item => {
    const reference = saved.get(item.id)
    const historical = reference && reference.versionId !== item.currentVersion.id
    return {
      id: item.id,
      selected: !!reference,
      versionId: reference?.versionId ?? item.currentVersion.id,
      currentVersionId: item.currentVersion.id,
      label: historical
        ? `已选历史版本 ${reference.versionId}（当前名称：${item.name}）`
        : `${item.currentVersion.name} · 版本 ${item.currentVersion.revision}`,
    }
  })
  for (const reference of selected) {
    if (available.some(item => item.id === reference.id)) continue
    choices.push({id: reference.id, selected: true, versionId: reference.versionId, currentVersionId: null,
      label: `已保存角色 · 版本 ${reference.versionId}（未在当前列表中）`})
  }
  return choices
}

function sameSelection(left: string[], right: string[]) {
  const sortedRight = [...right].sort()
  return left.length === right.length && [...left].sort().every((id, index) => id === sortedRight[index])
}

// Describe changes against an explicitly identified revision. This is a content
// comparison, not a price calculation or a prediction of completed artifacts.
export function storyboardChanges(before: StoryboardContent, after: StoryboardContent): string[] {
  const changes: string[] = []
  for (const [key, label] of [
    ['script', '脚本'], ['durationMs', '总时长'], ['aspectRatio', '比例'],
    ['resolution', '分辨率'], ['licenseRegion', '许可地域'], ['schemaVersion', '分镜结构'],
  ] as const) {
    if (before[key] !== after[key]) changes.push(`${label}已修改`)
  }
  const roles = (items: CharacterReference[]) => items.map(item => `${item.id}:${item.versionId}`)
  if (!sameSelection(roles(before.characters), roles(after.characters))) changes.push('项目角色版本引用已修改')

  const oldShots = new Map(before.shots.map(item => [item.id, item]))
  for (const [index, shot] of after.shots.entries()) {
    const old = oldShots.get(shot.id)
    const label = `镜头 ${index + 1}「${shot.title}」`
    if (!old) { changes.push(`新增${label}`); continue }
    for (const [key, field] of [
      ['title', '标题'], ['dialogue', '对白'], ['keyframeVersionId', '关键帧引用'], ['voiceCharacterId', '配音角色'],
    ] as const) {
      if (old[key] !== shot[key]) changes.push(`${label}：${field}已修改`)
    }
    if (old.startMs !== shot.startMs || old.endMs !== shot.endMs) changes.push(`${label}：时段已修改`)
    if (!sameSelection(old.characterIds, shot.characterIds)) changes.push(`${label}：角色选择已修改`)
  }
  for (const [index, old] of before.shots.entries()) {
    if (!after.shots.some(item => item.id === old.id)) changes.push(`移除镜头 ${index + 1}「${old.title}」`)
  }
  const commonBefore = before.shots.filter(item => after.shots.some(next => next.id === item.id)).map(item => item.id)
  const commonAfter = after.shots.filter(item => oldShots.has(item.id)).map(item => item.id)
  if (commonBefore.some((id, index) => id !== commonAfter[index])) changes.push('镜头顺序已修改')

  const oldAudio = new Map(before.audioTracks.map(item => [item.id, item]))
  for (const [index, audio] of after.audioTracks.entries()) {
    const old = oldAudio.get(audio.id)
    if (!old) { changes.push(`新增音轨 ${index + 1}`); continue }
    if (old.fileVersionId !== audio.fileVersionId) changes.push(`音轨 ${index + 1}：文件版本已修改`)
    if (old.startMs !== audio.startMs || old.endMs !== audio.endMs) changes.push(`音轨 ${index + 1}：位置已修改`)
    if (old.offsetMs !== audio.offsetMs) changes.push(`音轨 ${index + 1}：源偏移已修改`)
    if (old.fileSha256 !== audio.fileSha256) changes.push(`音轨 ${index + 1}：来源摘要已修改`)
    if (old.role !== audio.role) changes.push(`音轨 ${index + 1}：用途已修改`)
    if (old.gainMilli !== audio.gainMilli) changes.push(`音轨 ${index + 1}：增益已修改`)
  }
  for (const [index, old] of before.audioTracks.entries()) {
    if (!after.audioTracks.some(item => item.id === old.id)) changes.push(`移除音轨 ${index + 1}`)
  }
  if (JSON.stringify(before.captionCues ?? []) !== JSON.stringify(after.captionCues ?? [])) changes.push('独立字幕的文字或时段已修改')
  if (JSON.stringify(before.captionAlignments ?? []) !== JSON.stringify(after.captionAlignments ?? [])) changes.push('旁白字幕采纳记录已修改')
  if (JSON.stringify(before.nativeVideoPlan) !== JSON.stringify(after.nativeVideoPlan)) changes.push('原生镜头请求与裁剪规划已修改')
  return changes
}
