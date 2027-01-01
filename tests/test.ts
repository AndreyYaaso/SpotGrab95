// Live smoke test for the web app. Requires a running server (npm start),
// network access, Google Chrome and Node.js 22.6+ (to run TypeScript directly).
// Usage: node tests/test.ts [port]

import { chromium } from "playwright"
import assert from "node:assert/strict"
import fs from "node:fs"
import os from "node:os"

const port = process.argv[2] ?? "8765"
const base = "http://127.0.0.1:" + port
const trackUrl = "https://open.spotify.com/track/4cOdK2wGLETKBW3PvgPWqT"
const tempDirs = () => fs.readdirSync(os.tmpdir()).filter(name => name.startsWith("spotgrab-"))

async function main() {
  const browser = await chromium.launch({ channel: "chrome" })
  try {
    const page = await browser.newPage()
    page.setDefaultTimeout(30000)
    const errors: string[] = []
    page.on("pageerror", error => errors.push(error.message))

    await page.goto(base + "/")
    await page.fill("#url", trackUrl)
    await page.waitForSelector(".row")
    assert.equal(await page.locator("#save").isDisabled(), false, "download button is enabled")

    await page.selectOption("#format", "mp3")
    await page.click("#save")
    await page.waitForSelector("#modal:not([hidden])")
    const waitText = await page.textContent("#dlg-text")
    assert.match(waitText ?? "", /Wait please/, "waiting message is shown")

    await page.waitForFunction(
      () => {
        const ok = document.querySelector("#dlg-ok")
        return !!ok && !ok.hasAttribute("hidden")
      },
      null,
      { timeout: 180000 },
    )
    const readyText = await page.textContent("#dlg-text")
    assert.match(readyText ?? "", /Download ready/)

    const downloadEvent = page.waitForEvent("download", { timeout: 30000 })
    await page.click("#dlg-ok")
    const file = await downloadEvent
    assert.equal(await file.failure(), null)
    const saved = fs.readFileSync(await file.path())
    assert.ok(saved.length > 100_000, "downloaded file is not empty")
    assert.match(file.suggestedFilename(), /\.mp3$/)

    await page.waitForSelector("#modal", { state: "hidden" })
    await page.waitForTimeout(800)
    assert.equal(tempDirs().length, 0, "temporary files are removed")
    assert.deepEqual(errors, [])
    console.log(`Live test OK: ${file.suggestedFilename()} (${saved.length} bytes)`)
  } finally {
    await browser.close()
  }
}

main().catch(error => {
  console.error(error)
  process.exit(1)
})
