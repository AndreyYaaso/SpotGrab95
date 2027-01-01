import { readJSON, saveTracks, type Track, type Candidate, type ResponseData } from "./api"
import { get, fmtTime, fmtViews, modal, dlgOk, dlgCancel, dlgX, showModal, hideModal } from "./ui"
import { fetchPage, splitPages, SessionExpired, type Page } from "./playlist"
import { authorize, readLogin, exchange } from "./auth"

const link = get("url") as HTMLInputElement
const format = get("format") as HTMLSelectElement
const save = get("save") as HTMLButtonElement
const list = get("rows")
const statusLine = get("status")
let selected = new Set<number>()
let tracks: Track[] = []
let playlist = false
let request: AbortController | undefined
let busy = false

function update() {
  const n = selected.size
  const available = tracks.length
  save.title = ""
  save.disabled = busy || n === 0
  save.textContent = busy ? "Downloading…" : n > 1 ? "Save ZIP" : "Download"
  get("info").textContent = playlist
    ? n+" of "+tracks.length+" selected on this page"
    : tracks.length ? "1 track" : ""
  ;(get("all") as HTMLButtonElement).disabled = !available || n === available
  ;(get("none") as HTMLButtonElement).disabled = !n
  if (!tracks.length) return
  statusLine.textContent = !n ? "Select at least one track."
    : n === 1 ? "Ready to download one track from YouTube."
    : "Ready to download "+n+" tracks in one ZIP."
}

const searches = new Map<Track, Promise<void>>()
function loadCandidates(index: number) {
  const track = tracks[index]
  if (!track || searches.has(track)) return
  searches.set(track, searchCandidates(index).finally(() => searches.delete(track)))
}

async function searchCandidates(index: number) {
  const t = tracks[index]
  if (!t || t.sourceState === "loading" || t.sourceState === "done") return
  const signal = request?.signal
  t.sourceState = "loading"
  render()
  const params = new URLSearchParams({
    title: t.title, artist: t.artist, seconds: String(t.seconds || 0), limit: "4",
  })
  try {
    const data = await readJSON<{rows:Candidate[]}>("/candidates?"+params.toString(),signal)
    if (signal?.aborted) return
    t.candidates = data.rows
    t.chosen = data.rows[0]?.url
    t.sourceState = "done"
  } catch {
    if (signal?.aborted) return
    t.sourceState = "error"
  }
  if (tracks[index] === t) render()
}

function renderSources(row: HTMLElement, t: Track, i: number) {
  const panel = document.createElement("div")
  panel.className = "variants"
  if (!t.sourceState) {
    const pick = document.createElement("button")
    pick.type = "button"
    pick.textContent = "Choose YouTube variant…"
    pick.onclick = () => void loadCandidates(i)
    panel.append(pick)
  } else if (t.sourceState === "loading") {
    panel.textContent = "Searching YouTube for variants…"
  } else if (t.sourceState === "error") {
    const msg = document.createElement("span")
    msg.textContent = "Could not search YouTube. "
    const retry = document.createElement("button")
    retry.type = "button"
    retry.textContent = "Retry"
    retry.onclick = () => { t.sourceState = "idle"; void loadCandidates(i) }
    panel.append(msg, retry)
  } else if (!t.candidates?.length) {
    panel.textContent = "No YouTube variants found — the best guess will be used."
  } else {
    const c = t.candidates
    c.forEach((cand, k) => {
      const opt = document.createElement("div")
      opt.className = "cand"
      const radio = document.createElement("input")
      radio.type = "radio"
      radio.name = "cand-"+i
      radio.id = "cand-"+i+"-"+k
      radio.checked = t.chosen === cand.url
      radio.onchange = () => { t.chosen = cand.url; panel.querySelectorAll(".cand").forEach(el => el.classList.remove("picked")); opt.classList.add("picked") }
      if (radio.checked) opt.classList.add("picked")
      const a = document.createElement("a")
      a.href = cand.url
      a.target = "_blank"
      a.rel = "noopener noreferrer"
      a.textContent = cand.title
      a.title = "Open on YouTube"
      const info = document.createElement("span")
      info.className = "cand-info"
      const bits = [cand.channel || "?", fmtTime(cand.seconds)]
      if (cand.views) bits.push(fmtViews(cand.views)+" views")
      bits.push("match "+cand.score.toFixed(2))
      info.textContent = bits.join(" · ")
      opt.append(radio, a, info)
      panel.append(opt)
    })
  }
  row.append(panel)
}

function render() {
  pager()
  get("results").hidden = !tracks.length
  get("multi").hidden = !playlist

  list.replaceChildren()
  const fragment = document.createDocumentFragment()
  tracks.forEach((t, i) => {
    const row = document.createElement("div")
    const label = document.createElement("label")
    row.className = "row"
    const title = document.createElement("span")
    if (playlist) {
      const box = document.createElement("input")
      box.type = "checkbox"
      box.checked = selected.has(i)
      box.onchange = () => {
        if (box.checked) selected.add(i)
        else selected.delete(i)
        update()
      }
      title.append(box)
    }
    title.append(t.title)
    const artist = document.createElement("span")
    artist.textContent = t.artist
    const time = document.createElement("span")
    time.textContent = fmtTime(t.seconds)
    label.title = t.artist+" — "+t.title
    label.append(title, artist, time)
    row.append(label)
    if (playlist || t.sourceState) renderSources(row, t, i)
    fragment.append(row)
  })
  list.append(fragment)
  update()
}

async function load() {
  statusLine.classList.remove("error")
  request?.abort()
  request = new AbortController()
  const {signal} = request
  tracks = []
  pages.clear()
  page = 0
  paging = false
  selected = new Set()
  get("results").inert = false
  get("connect").hidden = library.hidden = true
  library.onchange = null
  link.placeholder = "Paste a track or playlist link"
  playlist = false
  get("notice").hidden = true
  render()
  const raw = link.value.trim()
  if (!raw) {
    statusLine.textContent = "Paste a Spotify track or playlist link."
    return
  }
  const url = raw.replace(/^spotify:(track|playlist):/, "https://open.spotify.com/$1/")
  let match = url.match(/(track|playlist)\/([a-zA-Z0-9]{22})/)
  if (!match && /^[a-zA-Z0-9]{22}$/.test(url)) match = ["", "track", url] as unknown as RegExpMatchArray
  if (!match) {
    statusLine.textContent = "Resolving link…"
    try {
      const resolved = await readJSON<{kind:string,key:string}>("/resolve?url="+encodeURIComponent(url),signal)
      match = ["", resolved.kind, resolved.key] as unknown as RegExpMatchArray
    } catch {
      if (signal.aborted) return
      statusLine.classList.add("error")
      statusLine.textContent = "Enter a valid Spotify track or playlist URL."
      return
    }
  }
  if (signal.aborted) return
  statusLine.textContent = "Loading "+match[1]+"…"
  try {
    const data = await readJSON<ResponseData>("/"+match[1]+"/"+match[2],signal)
    if (signal.aborted) return
    playlist = match[1] === "playlist"
    tracks = data.rows
    key = match[2]
    if (playlist) pages.set(0,{rows:tracks,selected,more:tracks.length===100})
    if (!playlist && tracks.length) selected.add(0)
    get("notice").textContent = data.notice
    get("notice").hidden = !data.notice
    render()
    get("list").scrollTop = 0
    if (!tracks.length) statusLine.textContent = "No tracks found."
    else if (!playlist) void loadCandidates(0)
  } catch {
    if (!signal.aborted) statusLine.classList.add("error")
    if (!signal.aborted) statusLine.textContent = "Could not load this link. Press Enter to retry."
  }
}

link.oninput = load
document.querySelector("form")!.onsubmit = event => { event.preventDefault(); void load() }
for (const id of ["all","none"]) {
  get(id).onclick = () => {
    selected.clear()
    if (id === "all") tracks.forEach((_,i) => selected.add(i))
    render()
  }
}

function openLinkedTrack() {
  const id = location.hash.match(/^#(track|playlist)=([a-zA-Z0-9]{22})$/)
  if (id) {
    link.value = "https://open.spotify.com/"+id[1]+"/"+id[2]
    void load()
  }
}
window.onhashchange = openLinkedTrack
let pages = new Map<number, Page>()
let page = 0, key = "", paging = false
let token = ""
const previous = get("prev") as HTMLButtonElement
const next = get("next") as HTMLButtonElement
const clientID = get("client") as HTMLInputElement
const library = get("library") as HTMLSelectElement
const fileInput = get("import") as HTMLInputElement

function pager() {
  const p = pages.get(page)
  get("pager").hidden = !playlist || !p || (!page && !p.more)
  if (!p) return
  previous.disabled = paging || page === 0
  next.disabled = paging || !p.more
  const count = p.total ? " of " + Math.ceil(p.total / 100) : ""
  get("page-label").textContent = paging ? "Loading…" : "Page " + (page+1) + count +
    " · " + (page*100+1) + "–" + (page*100+p.rows.length)
}
function message(text: string) {
  get("notice").hidden = !text
  get("notice").textContent = text
}
function showPage(n: number) {
  const p = pages.get(n)!
  page = n
  tracks = p.rows
  selected = p.selected
  get("connect").hidden = true
  message("")
  render()
  get("list").scrollTop = 0
}
async function changePage(n: number) {
  if (paging || busy || n < 0) return
  if (pages.has(n)) return showPage(n)
  if (!token) {
    get("connect").hidden = false
    clientID.focus()
    return
  }
  const signal = request!.signal
  paging = true
  pager()
  get("results").inert = true
  try {
    const {data,rows} = await fetchPage(key,n,token,signal)
    if (signal.aborted) return
    if (!rows.length) {
      if (!data.items.length) pages.get(page)!.more = false
      message(data.items.length ? "No available tracks on this page." : "End of playlist.")
      return
    }
    pages.set(n,{rows,selected:new Set(),more:!!data.next,total:data.total})
    for (const p of pages.values()) p.total = data.total
    showPage(n)
  } catch (e) {
    if (!signal.aborted) {
      if (e instanceof SessionExpired) token = ""
      message(e instanceof Error ? e.message : "Could not load this page.")
      get("connect").hidden = false
    }
  } finally {
    if (!signal.aborted) {
      get("results").inert = false
      paging = false
      pager()
    }
  }
}
previous.onclick = () => void changePage(page-1)
next.onclick = () => void changePage(page+1)

get("login").onclick = async () => {
  const client_id = clientID.value.trim()
  if (!/^[a-z0-9]{32}$/i.test(client_id)) return message("Enter your 32-character Spotify Client ID.")
  await authorize({client_id,key,rows:pages.get(0)!.rows,selection:[...pages.get(0)!.selected],target:page+1})
}
async function resumeLogin() {
  const a = readLogin()
  if (!a) return openLinkedTrack()
  key = a.key
  link.value = "https://open.spotify.com/playlist/"+key
  playlist = true
  request = new AbortController()
  const {signal} = request
  pages.set(0,{rows:a.rows,selected:new Set<number>(a.selection),more:true})
  showPage(0)
  clientID.value = a.client_id
  try {
    const accessToken = await exchange(a,signal)
    if (signal.aborted) return
    token = accessToken
    await changePage(a.target)
  } catch {
    if (!signal.aborted) message("Spotify connection failed. Click Next to retry.")
  }
}

fileInput.onchange = async () => {
  const file = fileInput.files?.[0]
  if (!file) return
  const signal = request!.signal
  try {
    const data = JSON.parse(await file.text())
    if (signal.aborted) return
    const sets = (data.playlists ?? [data]).filter((p:any)=>Array.isArray(p.items))
    if (!sets.length) throw Error()
    library.replaceChildren(...sets.map((p:any,i:number)=>new Option(p.name || "Playlist "+(i+1),String(i))))
    library.hidden = sets.length<2
    function importPage() {
      const p = sets[library.selectedIndex]
      const rows:Track[] = p.items.filter((v:any)=>typeof v.track?.trackName==="string")
        .map(({track:t}:any)=>({title:t.trackName,artist:t.artistName || "",seconds:0,id:t.trackUri?.split(":").pop()}))
      if (!rows.length) return message("No tracks found in this Spotify export.")
      pages = splitPages(rows)
      showPage(0)
      link.value = ""
      link.placeholder = "Local playlist · "+(p.name || file!.name)
    }
    library.onchange = importPage
    importPage()
  } catch { if (!signal.aborted) message("Choose a Spotify playlist export in JSON format.") }
  fileInput.value = ""
}
void resumeLogin()
save.onclick = async () => {
  if (busy || !selected.size) return
  const batch = tracks.filter((_, i) => selected.has(i))
  const ext = format.value.split("-")[0].replace("wav24", "wav")
  const filename = batch.length === 1
    ? (batch[0].artist+" - "+batch[0].title).replace(/[\\/:*?"<>|]/g, "_").slice(0,160)+"."+ext
    : "SpotGrab95.zip"
  statusLine.classList.remove("error")
  statusLine.textContent = ""
  busy = link.disabled = format.disabled = true
  get("results").inert = true
  update()
  const controller = new AbortController()
  let blobUrl = ""

  const finish = (message: string) => {
    if (blobUrl) { URL.revokeObjectURL(blobUrl); blobUrl = "" }
    hideModal()
    busy = link.disabled = format.disabled = false
    get("results").inert = false
    update()
    statusLine.textContent = message
  }
  const cancel = () => {
    controller.abort()
    finish("Download cancelled. Temporary files deleted.")
  }
  dlgCancel.onclick = cancel
  dlgX.onclick = cancel

  showModal("Wait please, we are downloading…", "wait")
  try {
    // Reuse any variant search already started by the UI.
    await Promise.all(batch.map(t => searches.get(t)))
    if (controller.signal.aborted) return
    blobUrl = URL.createObjectURL(await saveTracks(batch,format.value,controller.signal))
    if (controller.signal.aborted) { URL.revokeObjectURL(blobUrl); blobUrl = ""; return }
    showModal("Download ready: "+filename, "ready")
    dlgOk.onclick = () => {
      const a = document.createElement("a")
      a.download = filename
      a.href = blobUrl
      a.click()
      finish("Download started: "+filename)
    }
    dlgCancel.onclick = () => finish("Download cancelled. Temporary file deleted.")
  } catch (e) {
    if (controller.signal.aborted) return
    const msg = e instanceof Error && e.message ? e.message : "Download failed without an error message."
    showModal("Could not download: "+msg, "error")
    dlgOk.onclick = () => {
      hideModal()
      busy = link.disabled = format.disabled = false
      get("results").inert = false
      update()
      statusLine.classList.add("error")
      statusLine.textContent = "Download failed. Check the error above and press Enter on the link to retry."
    }
  }
}

window.addEventListener("keydown", event => {
  if (event.key === "Escape" && !modal.hidden) {
    event.preventDefault()
    dlgCancel.click()
  }
})
