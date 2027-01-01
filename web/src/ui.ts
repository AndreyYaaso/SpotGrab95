export const get = (id: string) => document.getElementById(id)!
export function fmtTime(seconds: number) {
  return seconds ? Math.floor(seconds / 60)+":"+String(Math.round(seconds) % 60).padStart(2,"0") : "—"
}

export function fmtViews(n: number) {
  if (!n) return ""
  if (n >= 1e9) return (n / 1e9).toFixed(1)+"B"
  if (n >= 1e6) return (n / 1e6).toFixed(1)+"M"
  if (n >= 1e3) return (n / 1e3).toFixed(0)+"K"
  return String(n)
}

export const modal = get("modal")
export const dlgText = get("dlg-text")
export const dlgProgress = get("dlg-progress")
export const dlgOk = get("dlg-ok") as HTMLButtonElement
export const dlgCancel = get("dlg-cancel") as HTMLButtonElement
export const dlgX = get("dlg-x") as HTMLButtonElement

export function showModal(text: string, mode: "wait" | "ready" | "error") {
  modal.hidden = false
  dlgText.textContent = text
  dlgProgress.hidden = mode !== "wait"
  dlgOk.hidden = mode === "wait"
  dlgOk.textContent = mode === "ready" ? "Save" : "OK"
  dlgCancel.hidden = mode === "error"
  dlgCancel.textContent = "Cancel"
  if (mode !== "wait") dlgOk.focus()
}

export function hideModal() {
  modal.hidden = true
}
