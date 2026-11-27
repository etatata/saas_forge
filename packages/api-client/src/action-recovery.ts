// Same-tab locators only. These records grant no authority and contain no bodies,
// credentials, prices or cached business results.
export interface RecoveryStorage {
  readonly length: number
  key(index: number): string | null
  getItem(key: string): string | null
  setItem(key: string, value: string): void
  removeItem(key: string): void
}
export interface ActionRecovery {
  workspaceId: string
  read(): unknown
  write(value: unknown): void
  clear(): void
}
const prefix = "saasforge-marketing-recovery-v1:"
const ownerKey = `${prefix}owner`
const limit = 4096
const blockedScopes = new Set<string>()
export const recoveryError = "无法安全读取或保存原操作的恢复记录，已停止提交。请保留当前输入，恢复浏览器存储后刷新并核对原操作；不要重复发起新操作。"

export function clearActionRecovery(storage: RecoveryStorage) {
  const keys: string[] = []
  for (let n = 0; n < storage.length; n++) {
    const key = storage.key(n)
    if (key?.startsWith(prefix)) keys.push(key)
  }
  // Invalidate old writers first, including when a subsequent removal fails.
  storage.removeItem(ownerKey)
  for (const key of keys) storage.removeItem(key)
}

function parseScope(scope: string): ["merchant", string, string | null] {
  const owner: unknown = JSON.parse(scope)
  if (!Array.isArray(owner) || owner.length !== 3 || owner[0] !== "merchant" || typeof owner[1] !== "string" || !owner[1] || (owner[2] !== null && (typeof owner[2] !== "string" || !owner[2])) || scope.length > 1024) throw new Error(recoveryError)
  return owner as ["merchant", string, string | null]
}

export function alignActionRecovery(storage: RecoveryStorage, scope: string) {
  const owner = parseScope(scope)
  const previous = storage.getItem(ownerKey)
  if (previous === null) {
    for (let n = 0; n < storage.length; n++) if (storage.key(n)?.startsWith(prefix)) throw new Error(recoveryError)
  }
  const previousOwner = previous === null ? null : parseScope(previous)
  // The spaces/account page does not abandon the last concrete workspace.
  if (owner[2] === null && (!previousOwner || previousOwner[1] === owner[1])) return
  if (previous !== scope) {
    clearActionRecovery(storage)
    if (owner[2] !== null) storage.setItem(ownerKey, scope)
  }
}

export function actionRecovery(storage: RecoveryStorage, scope: string, slot: readonly string[]): ActionRecovery {
  const owner = parseScope(scope)
  if (owner[2] === null || !slot.length || slot.some(part => !part || part.length > 256)) throw new Error(recoveryError)
  alignActionRecovery(storage, scope)
  const encodedSlot = JSON.stringify(slot)
  const key = `${prefix}${JSON.stringify([scope, slot])}`
  const current = () => { if (blockedScopes.has(scope) || storage.getItem(ownerKey) !== scope) throw new Error(recoveryError) }
  return {
    workspaceId: owner[2],
    read() {
      current()
      const raw = storage.getItem(key)
      if (raw === null) return null
      if (raw.length > limit) throw new Error(recoveryError)
      const record = JSON.parse(raw)
      if (!record || record.version !== 1 || record.scope !== scope || JSON.stringify(record.slot) !== encodedSlot || !Object.hasOwn(record, "data")) throw new Error(recoveryError)
      return record.data
    },
    write(data) {
      current()
      const raw = JSON.stringify({ version: 1, scope, slot, data })
      if (raw.length > limit) throw new Error(recoveryError)
      storage.setItem(key, raw)
      if (storage.getItem(key) !== raw) throw new Error(recoveryError)
    },
    clear() { current(); storage.removeItem(key) },
  }
}

// Clear locators only for the denied project in the current authorized scope.
export function clearProjectActionRecovery(storage: RecoveryStorage, scope: string, projectId: string) {
  try {
    const keys: string[] = []
    for (let n=0;n<storage.length;n++) {
      const key=storage.key(n)
      if(!key?.startsWith(prefix)||key===ownerKey)continue
      let address: unknown
      try { address=JSON.parse(key.slice(prefix.length)) } catch { continue }
      if(!Array.isArray(address)||address[0]!==scope||!Array.isArray(address[1]))continue
      const slot=address[1]
      if((slot[0]==='quote'||slot[0]==='wait-recovery'||slot[0]==='storyboard-narration'||slot[0]==='storyboard-production'||slot[0]==='marketing-regeneration'||slot[0]==='work-review')&&slot[1]===projectId){keys.push(key);continue}
      if(slot[0]!=='request')continue
      let record: {data?:{projectId?:string}}|null
      try { record=JSON.parse(storage.getItem(key)??'null') } catch { continue }
      if(record?.data?.projectId===projectId)keys.push(key)
    }
    for(const key of keys)storage.removeItem(key)
  } catch(error) {
    // A denied storage write cannot silently leave usable old locators.
    blockedScopes.add(scope)
    try { storage.removeItem(ownerKey) } catch { /* In-memory invalidation also rejects existing handles. */ }
    throw error
  }
}

export function browserActionRecovery(scope: string, slot: readonly string[]): ActionRecovery {
  return actionRecovery(window.sessionStorage, scope, slot)
}
export function clearBrowserActionRecovery() {
  if (typeof window === "undefined") return
  try { clearActionRecovery(window.sessionStorage) } catch { /* Unavailable storage fails closed at the next action. */ }
}
export function alignBrowserActionRecovery(scope: string) {
  try { alignActionRecovery(window.sessionStorage, scope) } catch { /* The action itself must fail closed if storage is unavailable. */ }
}

export function recoveryToken(value: unknown): value is string {
  return typeof value === "string" && value.length > 0 && value.length <= 256 && !/[\s\u0000-\u001f]/.test(value)
}
