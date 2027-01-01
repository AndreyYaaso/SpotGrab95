type Candidate = { id: string, title: string, channel: string, seconds: number, views: number, url: string, score: number }
type Track = {
  title: string, artist: string, seconds: number, id?: string,
  candidates?: Candidate[],
  sourceState?: "idle" | "loading" | "done" | "error",
  chosen?: string,
}
type ResponseData = { rows: Track[], notice: string }

const get = (id: string) => document.getElementById(id)!
const link = get("url") as HTMLInputElement
const format = get("format") as HTMLSelectElement
const save = get("save") as HTMLButtonElement
const list = get("rows")
const statusLine = get("status")
const selected = new Set<number>()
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
    ? n+" of "+tracks.length+" selected"
    : tracks.length ? "1 track" : ""
  ;(get("all") as HTMLButtonElement).disabled = !available || n === available
  ;(get("none") as HTMLButtonElement).disabled = !n
  if (!tracks.length) return
  statusLine.textContent = !n ? "Select at least one track."
    : n === 1 ? "Ready to download one track from YouTube."
    : "Ready to download "+n+" tracks in one ZIP."
}

function fmtTime(seconds: number) {
  return seconds ? Math.floor(seconds / 60)+":"+String(Math.round(seconds) % 60).padStart(2,"0") : "—"
}

function fmtViews(n: number) {
  if (!n) return ""
  if (n >= 1e9) return (n / 1e9).toFixed(1)+"B"
  if (n >= 1e6) return (n / 1e6).toFixed(1)+"M"
  if (n >= 1e3) return (n / 1e3).toFixed(0)+"K"
  return String(n)
}

async function loadCandidates(index: number) {
  const t = tracks[index]
  if (!t || t.sourceState === "loading" || t.sourceState === "done") return
  const signal = request?.signal
  t.sourceState = "loading"
  render()
  const params = new URLSearchParams({
    title: t.title, artist: t.artist, seconds: String(t.seconds || 0), limit: "4",
  })
  try {
    const res = await fetch("/candidates?"+params.toString(), {signal, cache:"no-store"})
    if (!res.ok) throw Error()
    const data: {rows: Candidate[]} = await res.json()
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
  selected.clear()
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
      const r = await fetch("/resolve?url="+encodeURIComponent(url), {signal, cache:"no-store"})
      if (!r.ok) throw Error()
      const resolved: {kind: string, key: string} = await r.json()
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
    const res = await fetch("/"+match[1]+"/"+match[2], {signal, cache:"no-store"})
    if (!res.ok) throw Error()
    const data: ResponseData = await res.json()
    if (signal.aborted) return
    playlist = match[1] === "playlist"
    tracks = data.rows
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
openLinkedTrack()

const modal = get("modal")
const dlgText = get("dlg-text")
const dlgProgress = get("dlg-progress")
const dlgOk = get("dlg-ok") as HTMLButtonElement
const dlgCancel = get("dlg-cancel") as HTMLButtonElement
const dlgX = get("dlg-x") as HTMLButtonElement

function showModal(text: string, mode: "wait" | "ready" | "error") {
  modal.hidden = false
  dlgText.textContent = text
  dlgProgress.hidden = mode !== "wait"
  dlgOk.hidden = mode === "wait"
  dlgOk.textContent = mode === "ready" ? "Save" : "OK"
  dlgCancel.hidden = mode === "error"
  dlgCancel.textContent = "Cancel"
  if (mode !== "wait") dlgOk.focus()
}

function hideModal() {
  modal.hidden = true
}

save.onclick = async () => {
  if (busy || !selected.size) return
  const batch = tracks.filter((_, i) => selected.has(i))
  const ext = format.value.split("-")[0].replace("wav24", "wav")
  const filename = batch.length === 1
    ? (batch[0].artist+" - "+batch[0].title).replace(/[\\/:*?"<>|]/g, "_").slice(0,160)+"."+ext
    : "SpotiDL.zip"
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
    const response = await fetch("/save", {
      method:"POST", headers:{"Content-Type":"application/json"},
      signal: controller.signal,
      body:JSON.stringify({format:format.value, tracks:batch.map(t => ({id:t.id, title:t.title, artist:t.artist, url:t.chosen ?? null}))})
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
    blobUrl = URL.createObjectURL(await response.blob())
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

