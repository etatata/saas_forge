import assert from "node:assert/strict"
import {test} from "node:test"
import {AuthError,type AuthSession} from "../src/auth.ts"
import {AdminSessionBoundary} from "../src/admin-boundary.ts"
const session=(id="one",identityDomain:"user"|"admin"="admin"):AuthSession=>({userId:id,email:`${id}@example.test`,identityDomain,permissions:[],expiresAt:"2026-11-08T00:00:00Z",reauthenticatedAt:null})
test("admin console opens only for an admin session",async()=>{
 const guard=new AdminSessionBoundary({async session(){return session()}});assert.equal(guard.snapshot().status,"checking")
 await guard.check();assert.equal(guard.snapshot().status,"allowed");assert.equal(guard.snapshot().email,"one@example.test")
})
test("user session or signed-out state is sent to the admin login",async()=>{
 const user=new AdminSessionBoundary({async session(){return session("one","user")}});await user.check()
 assert.equal(user.snapshot().status,"blocked");assert.equal(user.snapshot().destination,"/zh-CN/admin/login")
 const signedOut=new AdminSessionBoundary({async session(){throw new AuthError("UNAUTHENTICATED")}});await signedOut.check()
 assert.equal(signedOut.snapshot().destination,"/zh-CN/admin/login");assert.equal(signedOut.snapshot().email,"")
})
test("localized admin boundary preserves a safe locale return path", async () => {
 const guard=new AdminSessionBoundary({async session(){throw new AuthError("UNAUTHENTICATED")}}, {locale:"en-US", pathname:"/en-US/admin/users?status=active"})
 await guard.check()
 assert.equal(guard.snapshot().destination,"/en-US/admin/login?returnTo=%2Fen-US%2Fadmin%2Fusers%3Fstatus%3Dactive")
})
test("localized admin boundary drops unsafe return paths and preserves admin audience", async () => {
 const user=new AdminSessionBoundary({async session(){return session("one","user")}}, {locale:"en-US", pathname:"https://evil.example"})
 await user.check()
 assert.equal(user.snapshot().destination,"/en-US/admin/login")
 const admin=new AdminSessionBoundary({async session(){return session("one","admin")}}, {locale:"en-US", pathname:"/en-US/admin/users?token=a%2Bb"})
 await admin.check()
 assert.equal(admin.snapshot().status,"allowed")
})
test("admin account switch reloads instead of showing the previous account's console",async()=>{
 let user="one";const guard=new AdminSessionBoundary({async session(){return session(user)}});await guard.check()
 user="two";await guard.check();assert.equal(guard.snapshot().status,"blocked");assert.equal(guard.snapshot().destination,"reload");assert.equal(guard.snapshot().email,"")
})
test("late validation cannot restore a console cleared by logout",async()=>{
 let release:(s:AuthSession)=>void=()=>{};const api={session:()=>new Promise<AuthSession>(resolve=>{release=resolve})}
 const guard=new AdminSessionBoundary(api);const old=guard.check()
 api.session=async()=>{throw new AuthError("UNAUTHENTICATED")};await guard.check();release(session());await old
 assert.equal(guard.snapshot().status,"blocked");assert.equal(guard.snapshot().destination,"/zh-CN/admin/login")
})
test("service failure keeps the console hidden without redirecting",async()=>{
 const guard=new AdminSessionBoundary({async session(){throw new TypeError("offline")}});await guard.check()
 assert.equal(guard.snapshot().status,"blocked");assert.equal(guard.snapshot().destination,null);assert.ok(guard.snapshot().error)
})

test("a confirmed permission change destroys the old console before reopening",async()=>{
 let permissions=["content.read","content.configure"]
 const guard=new AdminSessionBoundary({async session(){return {...session(),permissions}}})
 await guard.check();permissions=["content.read"];await guard.check()
 assert.equal(guard.snapshot().status,"blocked")
 assert.equal(guard.snapshot().destination,"reload")
 assert.equal(guard.snapshot().userId,"");assert.deepEqual(guard.snapshot().permissions,[])
})

test("permission order alone does not discard same-scope input",async()=>{
 let permissions=["content.read","content.configure"]
 const guard=new AdminSessionBoundary({async session(){return {...session(),permissions}}})
 await guard.check();permissions.reverse();await guard.check()
 assert.equal(guard.snapshot().status,"allowed");assert.equal(guard.snapshot().destination,null)
})

test("an explicit session transition clears the same-account private subtree immediately",async()=>{
 const guard=new AdminSessionBoundary({async session(){return session()}})
 await guard.check();guard.invalidate(true)
 assert.equal(guard.snapshot().userId,"");assert.deepEqual(guard.snapshot().permissions,[])
 await guard.check();assert.equal(guard.snapshot().status,"allowed")
})
