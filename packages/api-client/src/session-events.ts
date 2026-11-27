import { clearBrowserActionRecovery } from "./action-recovery.ts"
export type SessionDomain = "merchant" | "admin"
const channelName = (domain: SessionDomain) => `saasforge-session-${domain}`
type SessionBus = { listeners: Set<() => void>; channel: BroadcastChannel | null; close(): void }
const buses = new Map<SessionDomain, SessionBus>()

function channelFor(domain: SessionDomain) {
  try { return typeof BroadcastChannel === "undefined" ? null : new BroadcastChannel(channelName(domain)) }
  catch { return null }
}
function notify(domain: SessionDomain, bus?: SessionBus) {
  if (domain === "merchant") clearBrowserActionRecovery()
  bus?.listeners.forEach(listener => listener())
}

// Keep the legacy credential-free message for already-open tabs. One shared
// channel per domain avoids echoing our synchronous local notification.
export function announceSessionChange(domain: SessionDomain) {
  const bus = buses.get(domain)
  notify(domain, bus)
  if (typeof window === "undefined") return
  const channel = bus ? bus.channel : channelFor(domain)
  try { channel?.postMessage("changed") }
  catch { /* A denied/closed channel falls back to storage below. */ }
  finally { if (!bus) channel?.close() }
  // Peers may have different capabilities. A successful broadcast must still
  // invalidate a tab whose channel constructor was denied. Duplicate signals
  // are safe: the boundaries cancel superseded validation generations.
  try { localStorage.setItem(channelName(domain), crypto.randomUUID()) }
  catch { /* Focus and page restoration still validate when storage is denied. */ }
}

export function onSessionChange(domain: SessionDomain, listener: () => void) {
  let bus = buses.get(domain)
  if (!bus) {
    const channel = channelFor(domain)
    const listeners = new Set<() => void>()
    const created: SessionBus = { listeners, channel, close: () => { channel?.close(); window.removeEventListener("storage", receive) } }
    const receive = (event: StorageEvent) => { if (event.key === channelName(domain)) notify(domain, created) }
    if (channel) channel.onmessage = event => { if (event.data === "changed") notify(domain, created) }
    window.addEventListener("storage", receive)
    buses.set(domain, created); bus = created
  }
  const changed = () => listener()
  bus.listeners.add(changed)
  let active = true
  return () => {
    if (!active) return
    active = false; bus.listeners.delete(changed)
    if (!bus.listeners.size) { bus.close(); buses.delete(domain) }
  }
}
