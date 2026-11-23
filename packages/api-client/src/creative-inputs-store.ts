import { creativeAccessLost } from './creative-errors.ts'
import { AuthError } from "./auth.ts"
import { creativeInputAPI, creativeInputError, type CreativeDraft, type CreativeInputAttachment, type CreativeInputContent, type CreativeInputMention, type CreativeInputSkill, type CreativeInputSummary } from "./creative-inputs.ts"

export type CreativeInputState = { draftId: string; revision: string; mode: "guided"|"advanced"; content: CreativeInputContent; summary: CreativeInputSummary|null; skills: CreativeInputSkill[]; loading: boolean; saving: boolean; dirty: boolean; error: string; notice: string; unavailable: boolean; loaded: boolean; denied: boolean; stale: boolean; conflict: CreativeDraft|null }
const empty = (): CreativeInputContent => ({ prompt: "", skillVersionId: null, attachments: [], mentions: [], preferences: { aspectRatio: "auto", duration: "smart_duration" } })
export class CreativeInputStore {
  private wid: string
  private draftId: string
  private listeners = new Set<() => void>(); private request?: AbortController; private timer?: ReturnType<typeof setTimeout>; private serial=Promise.resolve(); private generation=0; private editVersion=0
  private localEdits: Partial<CreativeInputContent> = {}
  private localMode?: "guided"|"advanced"
  private state: CreativeInputState
  constructor(wid: string, draftId = "main") { this.wid=wid; this.draftId=draftId; this.state={draftId,revision:"0",mode:"guided",content:empty(),summary:null,skills:[],loading:false,saving:false,dirty:false,error:"",notice:"",unavailable:false,loaded:false,denied:false,stale:false,conflict:null} }
  snapshot=()=>this.state; subscribe=(listener:()=>void)=>{this.listeners.add(listener);return()=>this.listeners.delete(listener)}
  private update(p:Partial<CreativeInputState>){this.state={...this.state,...p};this.listeners.forEach(x=>x())}
  async start() {
    clearTimeout(this.timer)
    this.request?.abort()
    const request = new AbortController()
    this.request = request
    const generation = ++this.generation
    const editVersion = this.editVersion
    const initialLoad = !this.state.loaded
    this.update({ loading: true, saving: false, error: "", summary: null })
    try {
      const [draft, skills] = await Promise.all([creativeInputAPI.get(this.wid, this.draftId, request.signal), creativeInputAPI.skills(this.wid, request.signal)])
      if (generation !== this.generation || request.signal.aborted) return
      if (initialLoad) {
        this.update({ revision: draft.revision, mode: this.localMode ?? draft.mode, content: { ...(draft.content ?? empty()), ...this.localEdits }, conflict: null })
        this.localEdits = {}; this.localMode = undefined
      } else if (!this.state.dirty && editVersion === this.editVersion || this.state.dirty && draft.mode===this.state.mode && JSON.stringify(draft.content)===JSON.stringify(this.state.content)) {
        this.update({ revision: draft.revision, mode: draft.mode, content: draft.content ?? empty(), dirty: false, conflict: null })
      } else if (draft.revision !== this.state.revision) this.update({ conflict: draft })
      this.update({ skills: skills.items, unavailable: false, loaded: true, denied: false, stale: false })
      if (!this.state.dirty) await this.refreshSummary(generation)
    } catch (error) {
      if (generation !== this.generation || request.signal.aborted) return
      if (error instanceof AuthError && error.code === "NOT_FOUND") {
        try {
          const skills = await creativeInputAPI.skills(this.wid, request.signal)
          if (generation === this.generation && !request.signal.aborted) {
            if (this.state.revision !== '0') this.deny(error)
            else {
              this.localEdits = {}; this.localMode = undefined
              this.update({ skills: skills.items, unavailable: false, loaded: true, denied: false, stale: false })
            }
          }
        } catch (inner) {
          if (generation === this.generation && !request.signal.aborted) this.failure(inner)
        }
      } else {
        this.failure(error)
      }
    } finally {
      if (generation === this.generation && !request.signal.aborted) {
        this.update({ loading: false })
        if (initialLoad && this.state.loaded && this.state.dirty && !this.state.unavailable) this.enqueueSave()
      }
    }
  }
  private deny(error: unknown) {
    this.generation++; clearTimeout(this.timer); this.request?.abort()
    this.localEdits = {}; this.localMode = undefined
    this.update({ content: empty(), revision: '0', summary: null, skills: [], dirty: false, saving: false, loading: false, loaded: false, denied: true, stale: false, error: creativeInputError(error), notice: '', conflict: null })
  }
  private failure(error: unknown) {
    if (creativeAccessLost(error)) { this.deny(error); return }
    this.update({ error: creativeInputError(error), stale: this.state.loaded, summary: null, saving: false, unavailable: error instanceof AuthError && error.code === 'CREATIVE_DRAFT_UNAVAILABLE' })
  }
  resolveConflict(useServer: boolean) {
    const server = this.state.conflict
    if (!server || this.state.denied || this.state.saving || this.state.loading) return
    this.editVersion++
    this.update({ revision: server.revision, ...(useServer ? { mode: server.mode, content: server.content ?? empty(), dirty: false } : { dirty: true }), conflict: null, summary: null, error: '', notice: useServer ? '已采用服务器草稿。' : '已核对服务器修订；请显式保存本地输入。' })
    if (useServer) void this.refreshSummary()
  }
  private enqueueSave(){clearTimeout(this.timer);this.timer=setTimeout(()=>{this.serial=this.serial.then(()=>this.save()).catch(()=>{})},500)}
  edit(patch:Partial<CreativeInputContent>){if(this.state.denied)return;if(!this.state.loaded)this.localEdits={...this.localEdits,...patch};this.editVersion++;this.update({content:{...this.state.content,...patch},dirty:true,notice:"",error:this.state.loaded?"":this.state.error});this.enqueueSave()}
  setMode(mode:"guided"|"advanced"){if(this.state.denied)return;if(!this.state.loaded)this.localMode=mode;this.editVersion++;this.update({mode,dirty:true});this.enqueueSave()}
  addAttachment(a:CreativeInputAttachment){this.edit({attachments:[...this.state.content.attachments,a]})}
  removeAttachment(id:string){this.edit({attachments:this.state.content.attachments.filter(a=>a.id!==id)})}
  addMention(m:CreativeInputMention){this.edit({mentions:[...this.state.content.mentions,m]})}
  removeMention(id:string){this.edit({mentions:this.state.content.mentions.filter(m=>m.id!==id)})}
  selectSkill(versionId:string|null){this.edit({skillVersionId:versionId,...(versionId!==this.state.content.skillVersionId?{productionProfileKey:undefined}:{})})}
  async save(){if(!!this.state.conflict||!this.state.loaded||this.state.denied||!this.state.dirty||this.state.unavailable||this.state.loading||this.state.saving)return;const g=this.generation;const version=this.editVersion;const revision=this.state.revision;const mode=this.state.mode;const content=JSON.stringify(this.state.content);this.update({saving:true,error:""});try{const draft=await creativeInputAPI.save(this.wid,this.draftId,{expectedRevision:revision,mode,content:this.state.content},this.request?.signal);if(g===this.generation){const unchanged=this.editVersion===version&&this.state.revision===revision&&this.state.mode===mode&&JSON.stringify(this.state.content)===content;this.update({revision:draft.revision,stale:false,dirty:!unchanged,notice:unchanged?"已自动保存":"已保存上一版，正在保存最新输入",saving:false});if(!unchanged)this.enqueueSave()}if(g===this.generation&&this.editVersion===version)await this.refreshSummary(g)}catch(error){if(g===this.generation)this.failure(error)}}
  async refreshSummary(g=this.generation){
    if(this.state.revision==='0'||this.state.dirty||this.state.denied)return
    const revision=this.state.revision;const version=this.editVersion
    try{const summary=await creativeInputAPI.summary(this.wid,this.draftId,revision,this.request?.signal)
      if(g===this.generation&&version===this.editVersion&&revision===this.state.revision)this.update({summary,stale:false})
    }catch(error){if(g===this.generation)this.failure(error)}
  }
  dispose(){this.generation++;clearTimeout(this.timer);this.request?.abort();this.listeners.clear()}
}
