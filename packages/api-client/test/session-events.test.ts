import assert from "node:assert/strict"
import test from "node:test"
import { announceSessionChange, onSessionChange } from "../src/session-events.ts"

function browser(channel: typeof BroadcastChannel | undefined) {
  const names = ['window', 'localStorage', 'BroadcastChannel'] as const
  const previous = Object.fromEntries(names.map(name => [name, Object.getOwnPropertyDescriptor(globalThis, name)]))
  const events = new EventTarget()
  const values = new Map<string, string>()
  const storage = { get length() { return values.size }, key: (n: number) => [...values.keys()][n] ?? null, getItem: (key: string) => values.get(key) ?? null, setItem: (key: string, value: string) => { values.set(key, value) }, removeItem: (key: string) => { values.delete(key) } }
  Object.defineProperty(globalThis, 'window', { configurable: true, value: Object.assign(events, { sessionStorage: storage }) })
  Object.defineProperty(globalThis, 'localStorage', { configurable: true, value: storage })
  Object.defineProperty(globalThis, 'BroadcastChannel', { configurable: true, value: channel })
  return { events, values, restore() { for (const name of names) { const descriptor = previous[name]; if (descriptor) Object.defineProperty(globalThis, name, descriptor); else Reflect.deleteProperty(globalThis, name) } } }
}

test('the initiating tab observes logout synchronously when BroadcastChannel is unavailable', () => {
  const b = browser(undefined); let changed = 0
  const off = onSessionChange('merchant', () => { changed++ })
  try {
    announceSessionChange('merchant')
    assert.equal(changed, 1, 'storage events are not sent back to the originating tab')
    assert.ok(b.values.has('saasforge-session-merchant'))
  } finally { off(); b.restore() }
})

test('a blocked channel constructor falls back to real storage notifications', () => {
  const Denied = class { constructor() { throw new DOMException('blocked', 'SecurityError') } } as unknown as typeof BroadcastChannel
  const b = browser(Denied); let changed = 0; let off = () => {}
  try {
    assert.doesNotThrow(() => { off = onSessionChange('merchant', () => { changed++ }) })
    const event = new Event('storage'); Object.defineProperty(event, 'key', { value: 'saasforge-session-merchant' }); b.events.dispatchEvent(event)
    assert.equal(changed, 1)
  } finally { off(); b.restore() }
})

test('available channels notify the initiating tab once and keep the legacy credential-free message', async () => {
  const channels: Channel[] = []; const sent: unknown[] = []
  class Channel {
    onmessage: ((event: {data:unknown}) => void) | null = null
    closed = false
    name: string
    constructor(name: string) { this.name=name; channels.push(this) }
    postMessage(data: unknown) { sent.push(data); for (const other of channels) if (other !== this && !other.closed && other.name === this.name) queueMicrotask(() => other.onmessage?.({data})) }
    close() { this.closed = true }
  }
  const b = browser(Channel as unknown as typeof BroadcastChannel); let changed = 0
  const off = onSessionChange('admin', () => { changed++ })
  try {
    announceSessionChange('admin'); assert.equal(changed, 1)
    await new Promise(resolve => setTimeout(resolve, 0)); assert.equal(changed, 1)
    assert.deepEqual(sent, ['changed'])
    const remote = new Channel('saasforge-session-admin');remote.postMessage('changed')
    await new Promise(resolve => setTimeout(resolve, 0));assert.equal(changed, 2)
    off();remote.postMessage('changed');await new Promise(resolve => setTimeout(resolve, 0));assert.equal(changed, 2);remote.close()
  } finally { off(); b.restore() }
})

test('blocked persistent storage cannot prevent same-tab session invalidation', () => {
  const b = browser(undefined);let changed = 0;const off = onSessionChange('merchant', () => { changed++ })
  const old = localStorage.setItem;localStorage.setItem=()=>{throw new DOMException('denied','SecurityError')}
  try { assert.doesNotThrow(()=>announceSessionChange('merchant'));assert.equal(changed,1) }
  finally { localStorage.setItem=old;off();b.restore() }
})

test('a working broadcaster also signals tabs whose channel constructor is denied', () => {
  const Working = class { onmessage = null; postMessage() {}; close() {} } as unknown as typeof BroadcastChannel
  const b = browser(Working); const off = onSessionChange('merchant', () => {})
  try {
    announceSessionChange('merchant')
    assert.ok(b.values.has('saasforge-session-merchant'), 'a storage-only peer must receive the same credential-free invalidation')
  } finally { off(); b.restore() }
})

test('an expired creative write immediately notifies the merchant identity boundary',async()=>{
 const b=browser(undefined);let changes=0;const off=onSessionChange('merchant',()=>{changes++})
 const {AuthError}=await import('../src/auth.ts');const {MarketingRequestStore}=await import('../src/marketing-request-store.ts')
 const store=new MarketingRequestStore('w',{projects:async()=>({items:[{id:'p',name:'合成项目',revision:'0',confirmationRequired:false,requiredConfirmations:[],selections:[]}],nextCursor:null}),submit:async()=>{throw new AuthError('UNAUTHENTICATED')}})
 try{await store.loadProjects();store.selectProject('p');await store.send({draftId:'main',revision:'1',licenseRegion:'CN'});assert.equal(changes,1)}finally{store.dispose();off();b.restore()}
})
