import type { Track } from "./api"

type Login = {client_id:string, key:string, rows:Track[], selection:number[], target:number}
// Authorization code with PKCE. No client secret is used or stored.
const redirectURI = location.origin+"/"
const base64url = (bytes: Uint8Array) => btoa(String.fromCharCode(...bytes))
  .replaceAll("+","-").replaceAll("/","_").replace(/=+$/,"")
export async function authorize(login:Login) {
  const {client_id} = login
  const state = base64url(crypto.getRandomValues(new Uint8Array(24)))
  const verifier = base64url(crypto.getRandomValues(new Uint8Array(48)))
  const digest = await crypto.subtle.digest("SHA-256",new TextEncoder().encode(verifier))
  sessionStorage.setItem("playlist-login",JSON.stringify({state,verifier,...login}))
  location.assign("https://accounts.spotify.com/authorize?"+new URLSearchParams({
    response_type:"code",client_id,redirect_uri:redirectURI,state,code_challenge_method:"S256",
    code_challenge:base64url(new Uint8Array(digest)),scope:"playlist-read-private"
  }))
}

export function readLogin() {
  const q = new URLSearchParams(location.search)
  const pending = sessionStorage.getItem("playlist-login")
  if (!pending || !q.has("state")) return
  history.replaceState(null,"","/")
  const a:Login & {state:string,verifier:string} = JSON.parse(pending)
  if (q.get("state")!==a.state) return
  sessionStorage.removeItem("playlist-login")
  return {...a, code:q.get("code")}
}

export async function exchange(a:NonNullable<ReturnType<typeof readLogin>>,signal:AbortSignal):Promise<string> {
    if (!a.code) throw Error("Missing authorization code")
    const res = await fetch("https://accounts.spotify.com/api/token",{method:"POST",signal,redirect:"error",
      body:new URLSearchParams({grant_type:"authorization_code",code:a.code,client_id:a.client_id,
        code_verifier:a.verifier,redirect_uri:redirectURI})})
    const data = await res.json()
    if (!res.ok || !data.access_token) throw Error()
    return data.access_token
}
