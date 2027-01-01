export type Candidate = { id: string, title: string, channel: string, seconds: number, views: number, url: string, score: number }
export type Track = {
  title: string, artist: string, seconds: number, id?: string,
  candidates?: Candidate[],
  sourceState?: "idle" | "loading" | "done" | "error",
  chosen?: string,
}
export type ResponseData = { rows: Track[], notice: string }

export async function readJSON<T>(url:string, signal?:AbortSignal):Promise<T> {
  const response = await fetch(url,{signal,cache:"no-store"})
  if (!response.ok) throw Error("HTTP "+response.status)
  return response.json()
}

export async function saveTracks(batch:Track[], format:string, signal:AbortSignal) {
    const response = await fetch("/save", {
      method:"POST", headers:{"Content-Type":"application/json"},
      signal,
      body:JSON.stringify({format, tracks:batch.map(t => ({id:t.id, title:t.title, artist:t.artist, seconds:t.seconds, url:t.chosen ?? null}))})
    })
    if (!response.ok) {
      const status = ("HTTP " + response.status + " " + response.statusText).trim()
      const body = (await response.text()).trim()
      let detail = body.startsWith("<") ? "Unexpected HTML response from /save" : body
      try {
        const data = JSON.parse(body)
        if (typeof data?.detail === "string") detail = data.detail
        if (Array.isArray(data?.detail)) {
          detail = data.detail.map((item: {msg: string}) => item.msg).join(", ")
        }
      } catch {
        // Keep plain-text errors from the server.
      }
      throw Error(detail ? status + ": " + detail.slice(0, 400) : status)
    }
    return response.blob()
}
