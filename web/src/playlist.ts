import type { Track } from "./api"
export type Page = { rows: Track[], selected: Set<number>, more: boolean, total?: number }
type APITrack = { name: string, id?: string, artists?: {name:string}[], duration_ms?: number }
type Item = { item?: APITrack, track?: APITrack }

export async function fetchPage(key:string,n:number,token:string,signal:AbortSignal) {
    const res = await fetch("https://api.spotify.com/v1/playlists/"+key+"/items?limit=100&offset="+n*100, {
      headers: { Authorization: "Bearer "+token }, signal, redirect: "error"
    })

    if (res.status === 401) throw new SessionExpired("Spotify session expired. Connect again.")
    if (!res.ok) throw Error("Spotify HTTP "+res.status+". Check playlist access or use a JSON export.")
    const data: {items: Item[], total: number, offset: number, next: string|null} = await res.json()
    if (data.offset !== n*100) throw Error("Spotify returned a different page.")
    const rows = data.items.map(v => v?.item ?? v?.track).filter((v): v is APITrack => !!v?.name)
      .map(v => ({title:v.name, artist:v.artists?.map(a=>a.name).join(", ") || "",
        seconds:Math.round((v.duration_ms || 0)/1000), id:v.id || undefined}))
    return {data,rows}
}
export class SessionExpired extends Error {}

export function splitPages(rows:Track[]) {
  const pages = new Map<number,Page>()
  for (let i=0;i<rows.length;i+=100) {
    pages.set(i/100,{rows:rows.slice(i,i+100),selected:new Set(),more:i+100<rows.length,total:rows.length})
  }
  return pages
}
